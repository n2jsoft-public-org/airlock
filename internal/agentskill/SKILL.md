---
name: airlock
description: Reach private resources (RDS and other SQL databases, EKS clusters, ElastiCache and Docker caches, DynamoDB tables, S3 buckets, CloudWatch Logs, SQS queues and SNS topics) through the airlock MCP tools. Use when the user asks to query a database, inspect a Kubernetes cluster, read a cache key, a DynamoDB item, an S3 object, Lambda / ECS logs or an SQS queue, or to investigate data or an incident in an AWS account.
---

# airlock

airlock opens connections to private resources (in AWS, on direct hosts or in the local Docker) and
serves MCP tools on them. Its tools come
in two shapes:

- **Gateway** (the airlock daemon): `list_targets`, `list_sessions`, `open_session`,
  `close_session`, `sign_in`, then `db_`, `k8s_`, `cache_`, `dynamo_`, `s3_`, `logs_` and `sqs_` tools taking a `session` id.
- **Session servers** (an airlock the user runs in a terminal): one MCP server per open session,
  whose tools carry no prefix (`query`, `list_tables`, `pod_logs`…).

## Workflow with the gateway

1. `list_sessions`: reuse a session already open on the target rather than opening another one.
2. `list_targets`: without `profile`, the saved connections and local databases (no AWS call);
   with `profile`, a live search of that AWS profile. Each target says whether it opens at once
   (`opens: auto`) or after the user approves it in the airlock dashboard (`opens: prompt`).
   A database server lists the `databases` seen at its last connection: to find a database or a
   table by name, pass it as `query` instead of opening every server (a matching table comes back
   in `tables` as `database.schema.table`).
3. `open_session` with a short, honest `reason`: the user reads it before approving. When
   approval is needed, tell the user to approve the session in the airlock dashboard.
4. Call the tools of the session's family (`tools:` in `list_sessions`) with its `session` id.
5. `close_session` on the sessions you opened once done. Sessions the user opened stay open.

A call answering "AWS sign-in required" names its profile: call `sign_in` with it, tell the user to
confirm the AWS page that opens in their browser, then retry the call.

A `.airlock.json` at the root of the user's repository lists, by stack, the targets the project
uses: prefer those targets. The user opens a whole stack with `airlock up [stack]` in a terminal.

## Rules

- Stay read-only unless the user asked for a change. Ask for `writes` only for a change the user
  asked for, and confirm the exact statement or object before running it.
- Production targets deserve extra care: prefer narrow queries, never scan large tables or
  buckets to answer a question one targeted lookup answers.
- Show the user what you ran (the query, the key, the object) along with what it returned.
- Never copy secrets, passwords or tokens read from a resource into files or messages.

## Per resource

Tool names below are those of a session server; the gateway prefixes them with their family
(`db_query`, `k8s_pod_logs`, `cache_info`, `dynamo_scan`, `s3_list_objects`, `logs_query`).

- **SQL**: explore with `list_databases`, `list_tables` and `describe_table` before writing a
  query. `query` runs one SELECT/WITH statement and caps the rows. `export` writes all the rows
  of one to a local CSV/JSONL file and returns only its path: use it for large results or lists
  meant for another query or a migration, and tell the user the path. `run_script` runs a
  read-only script, a local `.sql` file included, without passing it inline. `query_plan`
  explains a slow query (SQL Server, PostgreSQL, MySQL and MariaDB).
- **Kubernetes**: `list_namespaces`, `list_resource_types`, then `list_resources` and
  `get_resource`; `list_events` and `pod_logs` for a failing workload.
- **Cache**: `info` first; `scan_keys` with a pattern rather than reading every key.
- **DynamoDB**: `describe_table` for its keys and indexes; prefer `query` (by key) over `scan`.
- **S3**: `list_objects` with a prefix; `head_object` before downloading a large object.
- **CloudWatch Logs**: `list_log_groups` with a prefix (`/aws/lambda/`, `/ecs/`), then
  `filter_events` to tail a group or `query` (Logs Insights, billed per GB scanned) over a short
  range first: widen it only when needed.
- **SQS and SNS**: `list_queues` then `get_queue` (counts, redrive policy, DLQ); `list_topics`,
  `get_topic`, `get_subscription`. `peek_messages` (writes only) counts as a receive and uses up a
  delivery, and is refused when `maxReceiveCount` is 2 or less: never re-read a message flagged
  `at_limit`, and ask the user before `repost_message` or `delete_message` (served only when the
  user's config allows dequeuing).

## No airlock tools?

- The gateway runs in the airlock daemon: the user enables it with
  `airlock config set mode daemon` and lists the AI clients it registers in with
  `airlock config set mcp.clients claude:user,codex:user` (any of claude, vscode, codex, cursor,
  gemini). `airlock daemon status` tells whether it runs and where it is registered.
- Without the daemon, the user opens a session with `airlock` (interactive) or
  `airlock rds <name>`: its MCP server is registered in the project's AI client files while it
  runs. The client may need to reload its MCP servers to see it.
