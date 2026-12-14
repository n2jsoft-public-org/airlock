# AI access with MCP

For **RDS PostgreSQL**, **MySQL**, **MariaDB** (Aurora included) and **SQL Server** sessions, **direct databases** (PostgreSQL, SQL Server, MySQL, MariaDB), local **Docker** databases and caches, **EKS** clusters and
**Redis / Valkey ElastiCache** caches, **DynamoDB** tables, **S3** buckets, **CloudWatch Logs** and **SQS / SNS**, airlock serves an MCP server on
`127.0.0.1` for as long as the session runs, so AI assistants can explore them: through the tunnel,
straight at the server for direct databases, or through the AWS API for DynamoDB, S3, CloudWatch Logs and SQS / SNS.

## Database tools

| Tool | Description |
|---|---|
| `list_databases` | List the databases of the instance |
| `list_tables` | List the tables of a database |
| `describe_table` | Show the columns of a table |
| `query` | Run a single read-only `SELECT` / `WITH` (on MySQL also `SHOW`, `DESCRIBE`, `EXPLAIN`; 200 rows by default, `max_rows` up to 1000; 30 s timeout) |
| `export` | Run a single read-only `SELECT` / `WITH`, validated like `query`, and write **all** its rows to a local file, CSV (default, with a header row, `NULL` as an empty field) or JSONL (`format`). The reply gives the path, row count, size, columns and format, never the rows. See below. |
| `query_plan` | Execution plan of a single read-only `SELECT` / `WITH`, summarized: operators with estimated and actual rows, costs, predicates and warnings; on SQL Server also seeks, missing indexes, parameter values and the `STATISTICS IO` and `TIME` output; on PostgreSQL timings, buffers and changed settings; on MySQL and MariaDB access types, keys, filtered rows and timings. See below. |
| `run_script` | Run a read-only script, from a local `.sql` file or inline, and return its result sets and the errors of the statements that failed. See below. |
| `execute` | Run a statement that modifies data. **Only with `--mcp-allow-writes`.** |

`export` is for results too large for `query`, or meant as the input of something else (the ids of
a migration, a list to check against another server): no row cap and no 4 KB text cut, a
`timeout_seconds` of 300 s by default and 1800 s at most (the server's statement timeout is raised
to match), and it stops at 1 GiB with `truncated: true`. The data stays on your machine, in a
directory per MCP server (mode 0700, files 0600):

```
~/.config/airlock/exports/<server>/<YYYYMMDD-HHMMSS>-<database>-<random>.csv   # $XDG_CONFIG_HOME/airlock when set
```

Exports are kept when the session closes, since they are used after the query: delete them when
done (`airlock uninstall --purge` removes them with the rest of `~/.config/airlock`). Loading a
local file back into `query` is not supported yet.

`query_plan` has two modes on every engine: `actual` (default) runs the statement in a transaction
always rolled back, `estimated` only plans it.

On **SQL Server**:

- `actual` runs the statement with `SET STATISTICS XML, IO, TIME ON`.
  A parameterized statement is passed as applications send it: `parameters` takes the declaration
  (`@p0 int, @p1 nvarchar(6)`) and `values` one value per parameter, and the statement runs through
  `sp_executesql`, so the plan is compiled for the same types and sniffed values as the application's.
- `estimated` compiles the statement (`SET SHOWPLAN_XML ON`). It takes no parameters: SQL Server does
  not compile the statement of `sp_executesql` without running it.

`include_xml` also returns the raw showplan, to save as a `.sqlplan` file and open in SSMS. The login
needs the `SHOWPLAN` permission in the database.

On **PostgreSQL** (12 or later):

- `actual` runs `EXPLAIN (ANALYZE, BUFFERS, VERBOSE, SETTINGS, FORMAT JSON)` in a read-only
  transaction, so a write hidden in a function fails instead of running.
- `estimated` runs `EXPLAIN (VERBOSE, FORMAT JSON)`.

A parameterized statement uses `$1`, `$2`… with `values`, one per parameter. PostgreSQL infers their
types: there is no `parameters` declaration, cast in the statement where the type cannot be inferred
(`$1::int`). The warnings point out big estimate misses, sequential scans reading many rows, and
sorts or hashes spilling to disk. `include_json` also returns the raw `EXPLAIN` output, for plan
visualizers such as [explain.dalibo.com](https://explain.dalibo.com).

On **MySQL** and **MariaDB**:

- `actual` runs `EXPLAIN ANALYZE FORMAT=JSON` (MySQL 8.3 or later), `EXPLAIN ANALYZE` (MySQL 8.0.18
  or later, Aurora MySQL 3) or `ANALYZE FORMAT=JSON` (MariaDB) in a read-only transaction always rolled
  back. On older MySQL versions, use `estimated`.
- `estimated` runs `EXPLAIN FORMAT=JSON`.

A parameterized statement uses `?` with `values`, one per parameter. The warnings point out large
full scans and big estimate misses. `include_json` also returns the raw `EXPLAIN FORMAT=JSON`
output (with MySQL's `actual` mode, from MySQL 8.3 only: before, its plan is a text tree).

MySQL schemas are databases: `list_tables` and `describe_table` default to the session's database,
and `list_tables` lists every readable database when the session has none. Reads run in a
`READ ONLY` transaction, with a 30 s server-side timeout (`max_execution_time`, or
`max_statement_time` on MariaDB). Each connection drops the `sql_mode` flags that change where a
string ends (`ANSI_QUOTES`, `NO_BACKSLASH_ESCAPES` and the modes that include them, such as `ANSI`),
so the read-only guard reads statements as the server does. An IAM sign-in needs a user created with
`IDENTIFIED WITH AWSAuthenticationPlugin AS 'RDS'`.

### Scripts

`run_script` takes `file_path`, the absolute path of a local `.sql` file (UTF-8, up to 16 MiB), or
the script itself in `sql`. A large generated script then never goes through the assistant. The
whole script runs in a transaction always rolled back, within `timeout_seconds` (60 s by default,
600 s at most; the server's statement timeout is raised to match, on SQL Server there is none). It also stops when the AI client gives up waiting (its own request timeout may be
shorter), and when the session closes. A statement that fails does not stop the next ones: the reply gives its error and
line, beside the result sets of the others (with at most `max_rows` rows in all). Every statement is
checked before the first one runs.

- On **PostgreSQL**, **MySQL** and **MariaDB**, statements are separated by `;` and each must be a
  read `query` accepts. The transaction is `READ ONLY`; on PostgreSQL each statement runs after a
  savepoint, so that an error does not abort the next statements.
- On **SQL Server**, `GO` lines separate batches. SQL Server has no read-only transaction, so each
  batch is checked: besides `SELECT` and `WITH`, it may `DECLARE` and `SET` variables (and display
  options such as `NOCOUNT`, `ANSI_NULLS` or `QUOTED_IDENTIFIER`), use `IF`,
  `WHILE`, `BEGIN … END` and `TRY … CATCH`, and create, fill and drop temporary tables (`#name`)
  and table variables (`@name`). Other writes, `EXEC`, transaction statements and global temporary
  tables (`##name`) are refused, and a batch may not start with a procedure name. When an error
  ends the transaction, the script stops. As for `query`, the check is a guardrail: the rolled-back
  transaction and the login's grants remain the boundary.

The audit log keeps the SQL of an inline script, and the path and SHA-256 of a script file.

## Kubernetes tools (EKS, always read-only)

| Tool | Description |
|---|---|
| `list_namespaces` | List the namespaces and their phase |
| `list_resource_types` | List the resource types of the cluster, custom resources included |
| `list_resources` | List objects of one type, summarized (status, ready, restarts, age…), with label and field selectors (max 500) |
| `get_resource` | Show one object as JSON |
| `pod_logs` | Read the last lines of a container's logs (max 2000 lines) |
| `list_events` | List recent events, newest first, optionally of one object (max 500) |

Lists and logs are cut at 256 KiB, with a `truncated` flag. `list_events` sorts the first 5000
events the API returns (it does not sort them); on busier clusters its reply carries a `note`
saying so: narrow with a namespace, kind or name.

The server signs in with an EKS token presigned by the AWS SDK, as your IAM identity: what it can read is what the
cluster's RBAC grants you (EKS access entry or `aws-auth`). **Secret values are never returned**:
names, types and keys are, every value reads `<redacted>`. `--mcp-allow-writes` does not apply.

## Cache tools (Redis OSS and Valkey ElastiCache)

| Tool | Description |
|---|---|
| `info` | Show `INFO` sections (server, memory, keyspace, stats, replication by default) and the number of keys |
| `scan_keys` | Find keys with `SCAN` (never `KEYS`), with their type and TTL (max 1000 per call) |
| `get_key` | Read a key of any type (string, hash, list, set, sorted set, stream), with TTL and memory usage |
| `command` | Run one read command (`GET`, `HGET`, `LRANGE`, `ZRANGE`, `TTL`, `XRANGE`, `SLOWLOG GET`…). Reads that may return more than 1000 items are refused: `LRANGE` and `ZRANGE` need a range such as `0 99`, `XRANGE` a `COUNT`, `ZRANGEBYSCORE` a `LIMIT`, `SRANDMEMBER` and `HRANDFIELD` a count from 1 to 1000; `get_key` reads whole keys. |
| `execute` | Run one command that modifies data. **Only with `--mcp-allow-writes`.** `FLUSHALL`, `FLUSHDB`, `KEYS`, `CONFIG`, scripts, blocking, Pub/Sub, replication and connection-state commands stay refused. |

Replies of `get_key`, `command` and `execute` are capped: strings and the items of collections are
cut at 64 KiB, arrays at 1000 items, and items stop being added once a reply reaches 256 KiB, with
a `truncated` flag. A value that is not valid UTF-8 (serialized or compressed data) comes back
base64-encoded as `{"base64": "…"}`, and a hash or stream field name as `"base64:…"`, rather than
with its bytes replaced.

The server signs in the way the cache asks, detected from the ElastiCache API:

| Cache | Sign-in |
|---|---|
| No AUTH token, no user group | none |
| AUTH token | password (user `default`), typed in the wizard or read from Secrets Manager (`--db-secret`) |
| RBAC user group | AWS IAM (`--db-user <user id>`, the wizard suggests the IAM users), a password, or Secrets Manager |

AWS IAM tokens are signed by airlock with your profile's credentials (it needs
`elasticache:Connect` on the cache and the user; the wizard's suggestions also use
`elasticache:DescribeUserGroups` and `elasticache:DescribeUsers`). TLS is used when the cache
encrypts in transit, always for serverless caches. Memcached sessions stay plain tunnels.

### Cluster mode

The server reads `INFO cluster` on first use; with `cluster_enabled:1` (cluster
mode enabled, serverless caches) it switches to a cluster client. When the cache user's ACL refuses
`INFO`, an `EXISTS` on two keys of different slots tells (a cluster answers `CROSSSLOT`); when that
is refused too, the cache is used as standalone and every tool result carries a warning. The nodes announce private
addresses only the jumphost reaches, so airlock opens one more SSM port forward to each node the
first time it is needed (`aws ssm start-session` through the same jumphost, on a free local port),
and keeps it until the session ends. A serverless cache announces its own endpoint, served by the
session's tunnel. Then:

- `get_key`, `command` and `execute` go to the shard of the key; commands over keys of several
  slots answer `CROSSSLOT`. `DBSIZE` adds up the keys of every primary; other commands without key
  (`SLOWLOG GET`, `CLIENT LIST`, `MEMORY STATS`…) run on the first primary by address, and the
  reply's `note` names it;
- `scan_keys` scans the primaries one after the other; its cursor is opaque (it names the node being
  scanned, as `<node address>@<cursor>`): pass it back as is. It fails when that node is no longer a
  primary (failover, resharding): start the scan again;
- `info` reads the sections of every primary (8 at a time), named `<node address> <section>`, and
  adds up their keys;
- only database 0 exists.

The read-only guard does not change: `CLUSTER`, `READONLY` and `ASKING` stay refused, airlock's
client sends what cluster discovery needs.

## DynamoDB tools

| Tool | Description |
|---|---|
| `list_tables` | List the tables of the region |
| `describe_table` | Keys, indexes, billing mode, item count and TTL of a table |
| `get_item`, `query`, `scan` | Read items (replies are capped, with a `truncated` flag) |
| `put_item`, `update_item`, `delete_item` | Modify items. **Only with `--mcp-allow-writes`.** |

A DynamoDB session is the region of a profile: no tunnel, no jumphost, no port. The tools run with
your profile's credentials, so the profile needs `dynamodb:ListTables`, `dynamodb:DescribeTable`,
`dynamodb:DescribeTimeToLive`, `dynamodb:GetItem`, `dynamodb:Query` and `dynamodb:Scan`, plus
`dynamodb:PutItem`, `dynamodb:UpdateItem` and `dynamodb:DeleteItem` for `--mcp-allow-writes`. No SSM
permission is needed, and `--no-mcp` is refused for DynamoDB (the MCP server is all it does).

## S3 tools

| Tool | Description |
|---|---|
| `list_buckets` | List the buckets of the account, with their region |
| `list_objects` | List one level of a bucket under a prefix, or every key with `recursive` |
| `head_object` | Size, type, date, ETag, storage class and user metadata of an object |
| `get_object` | Read an object: text in 256 KB slices, PNG, JPEG, GIF, WebP and PDF up to 3.75 MB, the metadata only for other binaries |
| `put_object`, `delete_object` | Write a text object (with `if_none_match` / `if_match`) or delete one. **Only with `--mcp-allow-writes`.** |

An S3 session is every bucket of a profile, in every region: no tunnel, no jumphost, no port. The
tools run with your profile's credentials, so the profile needs `s3:ListAllMyBuckets` (to open the
session), `s3:ListBucket` and `s3:GetObject` (`s3:GetObjectVersion` with `version_id`, and
`kms:Decrypt` for SSE-KMS objects), plus `s3:PutObject` and `s3:DeleteObject` for
`--mcp-allow-writes`. Compressed objects (`Content-Encoding: gzip`) and SSE-C objects are not read.
`--no-mcp` is refused for S3.

## CloudWatch Logs tools (always read-only)

| Tool | Description |
|---|---|
| `list_log_groups` | List the log groups of the region, by name `prefix` or `pattern`, with retention, stored bytes and class |
| `list_log_streams` | List the streams of a group, the most recently written first |
| `query` | Run a Logs Insights query on one or more groups over a time range (default the last 15 minutes): up to 1000 rows, with the records and bytes scanned. Waits 60 s, then stops the query |
| `filter_events` | Tail a group: its newest events matching a filter pattern over a time range, optionally only some streams (replies are capped, with a `truncated` flag) |

A CloudWatch Logs session is the region of a profile, like DynamoDB: no tunnel, no jumphost, no
port. Times are durations before now (`15m`, `1h`, `7d`) or RFC 3339. Logs Insights bills every GB
it scans: the tools default to a short range and report the bytes scanned. The profile needs
`logs:DescribeLogGroups` (to open the session), `logs:DescribeLogStreams`, `logs:StartQuery`,
`logs:GetQueryResults`, `logs:StopQuery` and `logs:FilterLogEvents`. `--no-mcp` and
`--mcp-allow-writes` are refused.

## SQS and SNS tools

| Tool | Description |
|---|---|
| `list_queues` | List the queues of the region by name `prefix`, 100 per page (`next` token), with their URL and whether they are FIFO |
| `get_queue` | Approximate visible, in-flight and delayed counts, timeouts, retention, FIFO settings, KMS key, redrive policy (`dead_letter_target_arn`, `max_receive_count`), access policy, tags, and the source queues of a dead-letter queue |
| `list_topics` | List the SNS topics of the region (`next` token) |
| `get_topic` | Attributes, subscriptions (protocol, endpoint, pending confirmation) and tags of a topic |
| `get_subscription` | Filter policy and its scope, raw message delivery, redrive policy, endpoint and protocol of a subscription |
| `peek_messages` | Read up to 10 messages of a queue without deleting them. **Only with `--mcp-allow-writes`, and read the warning below.** |
| `repost_message` | Send a copy of a message `peek_messages` found at its receive limit, then delete the original. **Only with `--mcp-allow-writes`, and with your consent.** |
| `delete_message` | Delete for good a message `peek_messages` returned (dequeue it). **Only with `--mcp-allow-writes` and the `modules.sqs.allowDequeue` setting, and with your consent.** |

An SQS and SNS session is the region of a profile, like DynamoDB: no tunnel, no jumphost, no port. A
queue is given by name or URL.

**`peek_messages` changes the queue.** Each read counts as a receive: it uses up one of the
consumer's deliveries (`ApproximateReceiveCount`), and the message is visible again after one
second. A message already at its `maxReceiveCount` is moved to the dead-letter queue by the read
itself and not returned. The tool therefore refuses to read a queue whose `maxReceiveCount` is 2 or
less, and flags each message with `deliveries_left` and `at_limit`: do not read an `at_limit`
message again. On a standard queue the result is a sample, not the head of the queue, and a busy
queue may return nothing.

**`repost_message` is best effort.** It only accepts a message `peek_messages` returned `at_limit`,
and sends the copy before deleting the original, so a failure deletes nothing. The copy has a new
message ID and age, the retention restarts, and the receive count restarts even if the consumer was
really failing on it (it will not reach the dead-letter queue this time); on a FIFO queue it goes to
the end of its group. The original was visible since the read: a consumer may have received it, so
it may survive as a duplicate, in the queue or its dead-letter queue. The result gives the new
message ID and whether SQS accepted the delete, never a promise that the original is gone. The
assistant is told to confirm with you first. A message can be reposted once per read: a repeat is
refused until it is peeked again, and a failed send keeps it (the copy may still exist, so check the
queue before trying again).

**`delete_message` is off by default.** It needs both a session opened with writes and
`modules.sqs.allowDequeue: true` in the [configuration](configuration.md) (an organization can lock it).
It deletes the message with the receipt of the `peek_messages` call that returned it, once per read:
a repeat or a message the session did not read is refused. The message was visible again one second
after the read, so if a consumer received it since, SQS accepts the delete but keeps the message. The
assistant is told to confirm with you first.

`get_queue` and `get_topic` treat tags (and, for queues, the source queues) as optional: without the
permission they still answer and list the gap in `warnings`. `get_topic` returns the first page of
subscriptions; pass its `subscriptions_next` as `subscriptions_start` for the next one.

The profile needs `sqs:ListQueues` (to open the session), `sqs:GetQueueUrl`,
`sqs:GetQueueAttributes`, `sqs:ListQueueTags`, `sqs:ListDeadLetterSourceQueues`, `sns:ListTopics`,
`sns:GetTopicAttributes`, `sns:ListSubscriptionsByTopic`, `sns:GetSubscriptionAttributes` and
`sns:ListTagsForResource`, plus `sqs:ReceiveMessage`, `sqs:SendMessage` and `sqs:DeleteMessage` for
`--mcp-allow-writes` and `delete_message` (and `kms:Decrypt` / `kms:GenerateDataKey` on queues encrypted with a customer
key). `--no-mcp` is refused.

## Registering the servers in AI clients

The server is registered as `<prefix>-<profile>-<instance>` for a database,
`<prefix>-<profile>-<cluster>-eks` for an EKS cluster and `<prefix>-<profile>-<cache>-cache` for a
cache, `<prefix>-<profile>-dynamodb-<region>` for DynamoDB, `<prefix>-<profile>-s3` for S3, `<prefix>-<profile>-logs-<region>` for CloudWatch Logs and `<prefix>-<profile>-sqs-<region>` for SQS and SNS (e.g. `airlock-dev-platform-eks`, `airlock-dev-sessions-cache`), so resources of the same
name never share one, in the configuration of the AI clients chosen by `mcp.clients` (or
`--mcp-clients`):

| Client | Name | Project file (`<client>`) | User file (`<client>:user`) | Detected by `auto` when |
|---|---|---|---|---|
| **Claude Code** | `claude` | `.mcp.json` | `~/.claude.json` (`$CLAUDE_CONFIG_DIR/.claude.json` when set), and Claude Desktop's `claude_desktop_config.json` | `.mcp.json` exists (`.claude/` alone is not enough) |
| **VS Code** | `vscode` | `.vscode/mcp.json` | `mcp.json` of the VS Code user settings directory | `.vscode/` exists |
| **Codex** | `codex` | `.codex/config.toml` | `~/.codex/config.toml` (`$CODEX_HOME/config.toml` when set) | `.codex/` exists |
| **Cursor** | `cursor` | `.cursor/mcp.json` | `~/.cursor/mcp.json` | `.cursor/` exists |
| **Gemini CLI** | `gemini` | `.gemini/settings.json` | `~/.gemini/settings.json` | `.gemini/` exists |

`mcp.clients` is `auto` by default: the project files of the clients the working directory uses.
For Claude Code, that means `.mcp.json` is only updated when it already exists: create it (`{}`)
or select `claude` to have airlock write it.
Otherwise it lists clients, comma-separated, each written in its project file, or in its user file
with `:user`. The user file serves every project, wherever airlock runs. `auto` can be combined with
the list, and `none` registers nothing:

```sh
airlock config set mcp.clients claude:user,codex   # Claude Code everywhere, Codex in the current project
airlock config set mcp.clients auto,codex:user     # detected project clients, plus Codex everywhere
airlock --mcp-clients none                        # this run only: register nowhere
```

`claude:user` also registers the servers in **Claude Desktop** when it is installed:
`claude_desktop_config.json` in `~/Library/Application Support/Claude` (macOS) or `%APPDATA%\Claude`
(Windows). Claude Desktop only launches stdio servers, so its entry runs `airlock mcp-proxy <url>`,
which relays the server with the token in `AIRLOCK_MCP_TOKEN`. Claude Desktop reads that file at
startup: restart it to see a server added while it runs. When the server comes back with other tools
(after `airlock update`), the proxy picks them up at the next tool call and tells Claude Desktop the
tool list changed, so it does not need a restart.

A client chosen explicitly gets its project file even when its directory does not exist yet. Project
files are never written when the working directory is your home directory: use `:user` there. Each
file is edited in place: the other servers and settings are kept. JSON files must be plain JSON,
without comments. Codex's TOML keeps its comments.

The entry is removed when the session stops. The prefix comes from `mcp.serverPrefix` (default `airlock`)
and is not repeated for profiles that already start with it: prefix `team` with profile `team-prod`
gives `team-prod-<instance>`. A red `WRITES` badge flags the sessions whose server can modify
data, in the sidebar and the compact pills. The dashboard's `MCP` row shows `read-only` or
`WRITES ENABLED`, the server name, its URL and the files it was written to. When no file was
written, it also shows the bearer token so you can configure a client by hand.

> [!IMPORTANT]
> Claude Code reads `.mcp.json` at startup and asks you to approve new project servers. If you open
> a session while Claude Code is already running, use `/mcp` to reconnect. Codex only loads a
> project's `.codex/config.toml` once you trust the project, and reads its servers at startup.

> [!WARNING]
> Claude Code rewrites `~/.claude.json` while it runs, so an entry written in it by `claude:user`
> can be lost if Claude Code saves that file at the same moment. Prefer the project file when
> Claude Code is open.

## Gateway (daemon mode)

With `"mode": "daemon"`, the daemon also serves the **gateway**: one MCP
server on `http://127.0.0.1:7821/mcp` (`mcp.gateway.port`), registered as `airlock` (the
`mcp.serverPrefix`) in the **user-level** files of the clients of `mcp.clients` (`claude:user`,
`codex:user`…; project files never get it). Its URL and token stay the same across daemon restarts,
so an open Claude Code keeps it without `/mcp`. The entry stays when the daemon stops on its own
(idle stop, a signal): it is still valid at the next start, and agents get connection errors until
`airlock` starts the daemon again. `airlock daemon stop` (and `Q`, or `airlock daemon restart`) and
`airlock uninstall` remove it. Through it an agent:

| Tool | Description |
|---|---|
| `list_targets` | The saved connections, direct databases and local Docker databases and caches, or a live search of an AWS profile, each telling whether it opens at once or after your approval. A database server lists the databases seen at its last connection (kept in `database-catalog.json` next to `saved-connections.json`), and `query` matches them too: an agent finds a database without opening every server. It also keeps the tables of each database (the first 50 databases, listed in the background when a session starts), and `query` matches table names: the target then lists the matching `tables` as `database.schema.table` |
| `list_sessions` | The running sessions, yours included, with their id and the tools that apply |
| `open_session` | Open a target, with a reason you read |
| `close_session` | Close a session an agent opened |
| `sign_in` | Sign an AWS profile in again: opens the AWS page in your browser, you confirm |
| `db_*`, `k8s_*`, `cache_*`, `dynamo_*`, `s3_*`, `logs_*`, `sqs_*` | The tools of the sessions above, with a `session` argument |

An opening asked by an agent shows an **approval dialog** in every open dashboard (`y` allow, `n`
deny, 2 minutes to answer); with no dashboard open it is refused at once. `agent.autoConnect` lets
agents open without asking: `non-prod` (targets outside the production environment) or `all`. Agents
never get writes unless `agent.writes` is `true`, not even on your own sessions opened with writes,
and a write request is always approved in a dashboard, also on a running session whose writes you,
a stack or another agent turned on.

`agent.approveWrites` says when: `opening` (the default) approves the opening of a session with
writes, whose writes then run freely; `each` approves **each write** instead, and the session opens
like a read-only one. A write the gateway relays (`db_execute`, and the S3, DynamoDB, SQS and cache
tools that modify data) then waits for a dashboard, which shows the agent, the target, the SQL or
command, and the `reason` the agent may give: **Allow once**, **Allow for this session** (its next
writes run without asking until it ends) or **Deny**. The TUI answers with `y`, `s` and `n`; the
desktop app takes a click to allow. A write nobody answers within 2 minutes, or the agent stops
waiting for, does not run. Sessions you open yourself are registered in your AI clients directly:
their calls do not go through the gateway, and are not asked. A session an agent opened carries `AGENT ·
<name>`, gets no IntelliJ data source nor entry of its own, signs in with the choices saved for that
connection, and closes after `agent.idleTimeout` (`30m`) without a call through the gateway. An agent
opening never signs in to AWS in the background: an expired SSO session is refused (or, when
approved, signs in in the approving dashboard's terminal). The agent can then call `sign_in`, which
opens the AWS sign-in page in your browser and waits up to 5 minutes for you to confirm it; your AI
client asks you before the call. A profile asking for an MFA code still needs `airlock sso-login`.

```sh
airlock config set mcp.clients auto,claude:user # register the gateway for Claude Code
airlock config set agent.autoConnect non-prod   # let agents open non-production targets alone
airlock config set agent.approveWrites each      # approve each agent write, its SQL shown
airlock daemon status                            # the gateway line: URL, files, or why it is off
```

## Agent skill

`airlock skills install` writes an `airlock` skill telling agents how to use these
tools (reuse sessions, read-only first, close what they opened): `.claude/skills/airlock/SKILL.md`
for Claude Code and `.agents/skills/airlock/SKILL.md` for VS Code, Codex, Cursor and Gemini CLI.
Without arguments it writes the files of the `mcp.clients` clients (`auto`: those the project uses,
from `.claude`, `.mcp.json`, `.vscode`, `.codex`, `.cursor` or `.gemini`), which a terminal offers
as a checklist of every skill file. Commit them to share the skill with the team, and run the
command again after `airlock update`. `airlock uninstall` removes the `--user` ones.

```sh
airlock skills install               # the mcp.clients files, checklist in a terminal
airlock skills install codex cursor  # only .agents/skills
airlock skills install --user        # ~/.claude/skills and ~/.agents/skills, for every project
```

## Credentials and write access

The MCP server of a database signs in with the session's [sign-in method](connecting.md#database-sign-in):

- **IAM token** (PostgreSQL, MySQL, MariaDB): short-lived tokens generated for the chosen database
  user, never stored.
- **Password**: kept in memory for the session; stored in the OS keychain only when you turn
  **Remember** on.
- **Secrets Manager**: the secret is read when the server signs in, and again after the database
  rejects the password (rotation); only its ARN is remembered.
- **Auto** (SQL Server): the read-only secrets of the instance tagged with
  `modules.sql.readOnlySecretTag`, one per database, or the RDS master user secret with MCP writes.
  Auto read-only needs that tag; **Password** and **Secrets Manager** work without it.

No password is ever written to a file: `saved-connections.json` holds the user, the sign-in method
and the secret ARN only. Read-only mode rests on the query guard, on a read-only transaction
(PostgreSQL, MySQL, MariaDB) and on the user itself: pick a user that is read-only in the database.

**Write access.** `--mcp-allow-writes`, or the `MCP` toggle on the review step, adds the destructive
`execute` tool (for DynamoDB, the `put_item`, `update_item` and `delete_item` tools; for S3,
`put_object` and `delete_object`; for SQS, `peek_messages` and `repost_message`: see their tables). The server still signs in as the chosen user,
so pick a user that is allowed to write: its grants decide what can change. With **Auto**, SQL
Server switches to the RDS master user secret (administrators only). `--no-mcp` disables the server
entirely; `mcp.enabled` set to `false` in `config.json` (the **MCP** toggle of the Settings screen, in the
terminal or the desktop app) does it for every session, and turns the gateway off too.

## Audit trail

Every MCP tool call is recorded. In the dashboard, press `m` on a session with an MCP server to see its MCP
calls: time, tool, database, namespace or cache db, items, duration, the SQL, Kubernetes request or cache command, and errors, including statements the read-only
guard rejected (the last 500 per session).

The calls of every session are also appended to a daily audit log, one JSON object per line:

```
~/.config/airlock/logs/mcp-queries-YYYY-MM-DD.jsonl    # $XDG_CONFIG_HOME/airlock/logs when set
```

```sh
jq -r 'select(.sql) | "\(.time) \(.server) \(.sql)"' ~/.config/airlock/logs/mcp-queries-*.jsonl
jq -r 'select(.command) | "\(.time) \(.server) db\(.db) \(.command)"' ~/.config/airlock/logs/mcp-queries-*.jsonl
```

In daemon mode the MCP gateway adds its own lines: each `open_session` and `close_session` with its
`decision`, and the calls it refuses before they reach a session (a write while `agent.writes` is
off, a read-only session, the wrong kind of tool) as `refused: <reason>`, with the SQL tried:

```sh
jq -r 'select(.decision) | "\(.time) \(.tool) \(.target) \(.decision)"' ~/.config/airlock/logs/mcp-queries-*.jsonl
```

Result rows are never logged. The files are readable by your user only, since statements may
contain sensitive values.
