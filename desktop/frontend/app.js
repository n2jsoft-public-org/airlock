import { Events, Call, Dialogs } from "/wails/runtime.js";

/* ---------- Plumbing ---------- */

const $ = (id) => document.getElementById(id);
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
const api = (method, ...args) => Call.ByName(`main.API.${method}`, ...args);
const wiz = (method, ...args) => Call.ByName(`main.Wizard.${method}`, ...args);

let TEXT = {};
let LANG = "en";
// t returns the text of key, its %s/%d filled in order with args.
function t(key, ...args) {
  let i = 0;
  return (TEXT[key] ?? key).replace(/%[sd]/g, () => String(args[i++] ?? ""));
}
// plural picks key.one or key.other as Go's i18n.Plural does: French uses one for 0 and 1.
const plural = (n, key) => t(`${key}.${n === 1 || (n === 0 && LANG === "fr") ? "one" : "other"}`, n);

// errText is the message of a failed call; errField the form field it names, if any.
function errText(e) {
  return e?.cause?.message || e?.message || String(e);
}
const errField = (e) => e?.cause?.field || "";

let toastTimer;
function toast(text, bad = false) {
  const el = $("toast");
  el.textContent = text;
  el.classList.toggle("bad", bad);
  el.classList.add("on");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => el.classList.remove("on"), bad ? 7000 : 3500);
}
// run calls fn and shows its failure; it returns fn's result, or undefined when it failed.
async function run(fn) {
  try {
    return await fn();
  } catch (e) {
    toast(errText(e), true);
    return undefined;
  }
}

function hhmmss(t) {
  const d = new Date(t);
  return d.toLocaleTimeString(LANG, { hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false });
}
// uptime is the TUI's formatUptime.
function uptime(start, end) {
  if (!start || start.startsWith("0001")) return "";
  const stop = end && !end.startsWith("0001") ? new Date(end) : new Date();
  const s = Math.max(0, Math.round((stop - new Date(start)) / 1000));
  if (s >= 3600) return `${Math.floor(s / 3600)}h ${String(Math.floor(s / 60) % 60).padStart(2, "0")}m`;
  if (s >= 60) return `${Math.floor(s / 60)}m ${String(s % 60).padStart(2, "0")}s`;
  return `${s}s`;
}
function ago(time) {
  const s = Math.max(0, (Date.now() - new Date(time)) / 1000);
  if (s < 60) return t("desktop.ago.now");
  if (s < 3600) return t("desktop.ago.minutes", Math.round(s / 60));
  if (s < 86400) return t("desktop.ago.hours", Math.round(s / 3600));
  return t("desktop.ago.days", Math.round(s / 86400));
}

const badgeKind = (kind) => `<span class="badge kind">${esc(kind)}</span>`;
function badgeEnv(env, prod) {
  if (prod) return `<span class="badge prod">${esc((env || "prod").toUpperCase())}</span>`;
  return env ? `<span class="badge env">${esc(env.toUpperCase())}</span>` : "";
}
const badgeWrites = (on) => (on ? `<span class="badge writes">WRITES</span>` : "");
const badgeAgent = (agent) => (agent ? `<span class="badge agent">${esc(agent)}</span>` : "");

/* ---------- State ---------- */

const state = {
  view: { sessions: [], approvals: [], daemon: "" },
  connected: false,
  selected: 0,
  tab: "logs",
  follow: true,
  logs: new Map(), // session id → lines
  modal: null, // the open dialog: {kind, ...}
  term: null, // the running sign-in command: {id, purpose, command, output, done, err}
  answering: new Set(),
  hatchShownAt: 0, // when the request on screen appeared
};

const sessions = () => state.view.sessions ?? [];
const active = () => sessions().filter((s) => s.active);
const ended = () => sessions().filter((s) => !s.active);
const ordered = () => [...active(), ...ended()];
const current = () => sessions().find((s) => s.id === state.selected) ?? null;

/* ---------- Header ---------- */

function renderTop() {
  const approvals = state.view.approvals ?? [];
  const open = active();
  const prod = open.filter((s) => s.prod);
  let tone, title, line;
  if (!state.connected && !state.view.daemon) {
    [tone, title, line] = ["off", t("desktop.state.connecting"), t("desktop.state.looking")];
  } else if (state.view.daemon) {
    [tone, title, line] = ["off", t("desktop.state.off"), state.view.daemon];
  } else if (approvals.length) {
    tone = "wait";
    title = t("desktop.state.waiting");
    line = approvals.length > 1 ? t("desktop.state.asks_many", approvals.length)
      : t(approvals[0].kind === "write" ? "desktop.state.asks_write" : "desktop.state.asks", approvals[0].agent || t("desktop.agent"), approvals[0].target);
  } else if (prod.length) {
    [tone, title, line] = ["prod", t("desktop.state.prod"), prod.map((s) => s.target).join(", ")];
  } else if (open.length) {
    [tone, title, line] = ["open", plural(open.length, "desktop.state.open"), open.map((s) => s.target).join(", ")];
  } else {
    [tone, title, line] = ["sealed", t("desktop.state.sealed"), t("desktop.state.none")];
  }
  $("top").dataset.tone = tone;
  $("state-title").textContent = title;
  $("state-line").textContent = line;
  $("new-btn").innerHTML = `${esc(t("desktop.new"))} <kbd>N</kbd>`;
  $("settings-btn").innerHTML = `${esc(t("desktop.settings"))} <kbd>,</kbd>`;
  $("new-btn").disabled = !!state.view.daemon;
}

/* ---------- Sidebar ---------- */

function card(s, index) {
  const addr = s.address ? esc(s.address) : "";
  const n = index < 9 ? `<span class="n">${index + 1}</span>` : "";
  return `<div class="card ${s.id === state.selected ? "on" : ""} ${s.prod ? "prod" : ""}" data-select="${s.id}" data-tone="${s.tone}">
    <div class="t">${badgeKind(s.kind)}<b>${esc(s.target)}</b>${n}</div>
    <div class="s"><span class="dot"></span><span class="tone-${s.tone}">${esc(s.status)}</span></div>
    <div class="a">${addr}</div>
    <div class="o">${badgeEnv(s.env, s.prod)} ${badgeWrites(s.writes)} ${badgeAgent(s.agent)} ${esc(s.origin)} · <span data-uptime="${s.id}">${uptime(s.startedAt, s.endedAt)}</span></div>
  </div>`;
}

function renderSide() {
  const list = ordered();
  const open = active();
  const closed = ended();
  let html = `<h2><span>${esc(t("ui.ssm_session_view.sessions"))}</span><span>${open.length}</span></h2>`;
  html += open.length ? open.map((s) => card(s, list.indexOf(s))).join("")
    : `<p class="empty">${esc(t("desktop.side.none"))}</p>`;
  if (closed.length) {
    const keep = $("side").querySelector("details")?.open ?? closed.some((s) => s.id === state.selected);
    html += `<details ${keep ? "open" : ""}><summary>${esc(plural(closed.length, "desktop.side.closed"))}</summary>${closed.map((s) => card(s, list.indexOf(s))).join("")}</details>`;
  }
  if (!state.view.daemon && state.connected) {
    html += `<div class="side-foot"><button class="btn ghost small" data-act="stop-all">${esc(t("desktop.stop_all_btn"))} <kbd>⇧Q</kbd></button></div>`;
  }
  $("side").innerHTML = html;
}

/* ---------- Details ---------- */

function actionButtons(s) {
  const a = s.actions || {};
  const b = [];
  if (s.copies?.length) b.push(`<button class="btn" data-act="copy">${esc(t("desktop.act.copy"))} <kbd>C</kbd></button>`);
  if (a.password) b.push(`<button class="btn" data-act="password">${esc(t("desktop.act.password"))} <kbd>P</kbd></button>`);
  if (a.signIn) b.push(`<button class="btn" data-act="signin">${esc(t("desktop.act.signin"))} <kbd>A</kbd></button>`);
  if (a.signInAws) b.push(`<button class="btn" data-act="signin-aws">${esc(t("desktop.act.signin_aws"))} <kbd>R</kbd></button>`);
  if (a.restart) b.push(`<button class="btn" data-act="restart">${esc(t("desktop.act.restart"))} <kbd>R</kbd></button>`);
  if (a.stop) b.push(`<button class="btn" data-act="stop">${esc(t("desktop.act.stop"))} <kbd>X</kbd></button>`);
  if (a.remove) b.push(`<button class="btn ghost" data-act="remove">${esc(t("desktop.act.remove"))} <kbd>X</kbd></button>`);
  return b.join("");
}

// fieldRow is a row of the details; its action (password, sign-in) is a button of the header.
function fieldRow(f) {
  return `<dt>${esc(f.label)}</dt><dd class="${f.mono ? "mono" : ""} sel"><span class="${f.tone ? "tone-" + f.tone : ""}">${esc(f.value)}</span></dd>`;
}

function renderDetail() {
  const s = current();
  const el = $("detail");
  if (state.view.daemon) {
    el.innerHTML = `<div class="blank"><h2>${esc(t("desktop.state.off"))}</h2><p>${esc(state.view.daemon)}</p></div>`;
    return;
  }
  if (!s) {
    el.innerHTML = `<div class="blank"><h2>${esc(t("ui.ssm_session_view.no_active_session"))}</h2>
      <p>${esc(t("desktop.empty.hint"))}</p><p><button class="btn primary" data-act="new">${esc(t("desktop.new"))} <kbd>N</kbd></button></p></div>`;
    return;
  }
  const scroll = el.querySelector(".scroll");
  const keepTop = scroll && !state.follow ? scroll.scrollTop : null;
  const fields = [...s.fields];
  fields.splice(s.fields.findIndex((f) => f.label === t("ui.jumphost_flow_view.aws")) + 1 || fields.length, 0,
    { label: t("ui.ssm_session_view.uptime"), value: uptime(s.startedAt, s.endedAt), uptime: true });
  el.innerHTML = `
    <div class="d-head ${s.prod ? "prod" : ""}">
      <div class="d-title">${badgeKind(s.kind)}<h2 class="sel">${esc(s.target)}</h2>${badgeEnv(s.env, s.prod)}${badgeWrites(s.writes)}${badgeAgent(s.agent)}
        <span class="d-status tone-${s.tone}" data-tone="${s.tone}"><span class="dot"></span>${esc(s.status)}</span></div>
      <div class="d-actions">${actionButtons(s)}</div>
    </div>
    <dl class="fields">${fields.map((f) => (f.uptime ? `<dt>${esc(f.label)}</dt><dd data-uptime="${s.id}">${esc(f.value)}</dd>` : fieldRow(f))).join("")}</dl>
    <div class="pane">
      <div class="tabs">
        <button class="tab ${state.tab === "logs" || !s.hasMcp ? "on" : ""}" data-tab="logs">${esc(t("ui.ssm_session_view.logs"))}</button>
        ${s.hasMcp ? `<button class="tab ${state.tab === "mcp" ? "on" : ""}" data-tab="mcp">${esc(t("ui.ssm_session_view.mcp_calls"))}<span class="count">${s.mcpTotal}</span></button>` : ""}
        <span class="follow ${state.follow ? "live" : "paused"}" data-act="follow">${state.follow ? `● ${esc(t("desktop.live"))}` : esc(t("desktop.paused"))}</span>
      </div>
      <div class="scroll" id="scroll">${state.tab === "mcp" && s.hasMcp ? queriesHTML(s) : logsHTML(s.id)}</div>
    </div>`;
  const next = el.querySelector(".scroll");
  if (state.follow) next.scrollTop = next.scrollHeight;
  else if (keepTop !== null) next.scrollTop = keepTop;
  next.addEventListener("scroll", () => {
    const atBottom = next.scrollHeight - next.scrollTop - next.clientHeight < 8;
    if (atBottom !== state.follow) {
      state.follow = atBottom;
      const f = el.querySelector(".follow");
      f.className = `follow ${atBottom ? "live" : "paused"}`;
      f.innerHTML = atBottom ? `● ${esc(t("desktop.live"))}` : esc(t("desktop.paused"));
    }
  });
}

// logClass colors a log line as the TUI's logStyle does.
function logClass(text) {
  const l = text.toLowerCase();
  if (l.includes("error") || l.includes("failed") || l.includes("cannot")) return "bad";
  if (l.includes("warning")) return "warn";
  if (/Waiting for connections|Connection accepted|opened for sessionId/.test(text)) return "good";
  if (/^(Starting session|Stopping session|Session )/.test(text)) return "quiet";
  return "";
}
const logLine = (l) => `<time>${hhmmss(l.at)}</time><span class="${logClass(l.text)}">${esc(l.text)}</span>`;
function logsHTML(id) {
  const lines = state.logs.get(id);
  if (!lines) return `<p class="note">…</p>`;
  if (!lines.length) return `<p class="note">${esc(t("desktop.no_logs"))}</p>`;
  return `<div class="log">${lines.map(logLine).join("")}</div>`;
}

function queriesHTML(s) {
  const qs = s.queries ?? [];
  if (!qs.length) {
    let html = `<p class="note">${esc(t("ui.ssm_mcp_queries.no_mcp_calls_yet"))}</p>`;
    if (s.mcpLogDir) html += `<p class="note faint">${esc(t("ui.queries.logged_to", s.mcpLogDir))}</p>`;
    return html;
  }
  let html = "";
  const hidden = s.mcpTotal - qs.length;
  if (hidden > 0) html += `<p class="note faint">${esc(t("ui.ssm_mcp_queries.older_calls_not_shown", hidden))}</p>`;
  html += qs.map((q) => `<div class="q">
      <time>${hhmmss(q.time)}</time>
      <div>
        <p class="h"><b class="${q.tool === "execute" ? "exec" : ""}">${esc(q.tool)}</b><span>${esc(q.subject)}</span><span class="sum ${q.error ? "tone-bad" : ""}">${esc(q.summary)}</span></p>
        ${q.detail ? `<pre>${esc(q.detail)}</pre>` : ""}
        ${q.error ? `<p class="err">${esc(q.error)}</p>` : ""}
        ${q.logError ? `<p class="warn">${esc(t("ui.ssm_mcp_queries.not_saved_to_audit"))}${esc(q.logError)}</p>` : ""}
      </div></div>`).join("");
  return html;
}

function appendLines(id, lines) {
  if (id !== state.selected || state.tab === "mcp") return;
  const box = $("scroll");
  const log = box?.querySelector(".log");
  if (!log) return renderDetail();
  log.insertAdjacentHTML("beforeend", lines.map(logLine).join(""));
  if (state.follow) box.scrollTop = box.scrollHeight;
}

async function select(id) {
  if (state.selected !== id) {
    state.selected = id;
    state.follow = true;
    if (!current()?.hasMcp) state.tab = "logs";
  }
  if (!state.logs.has(id)) {
    const lines = await run(() => api("Logs", id));
    state.logs.set(id, lines ?? []);
  }
  renderSide();
  renderDetail();
}

/* ---------- Dialogs ---------- */

function openModal(m) {
  state.modal = m;
  renderLayer();
}
function closeModal() {
  state.modal = null;
  renderLayer();
}

// renderLayer shows, by priority: a pending approval, the running sign-in command, the open dialog.
function renderLayer() {
  const layer = $("layer");
  const approvals = state.view.daemon ? [] : state.view.approvals ?? [];
  let html = "";
  if (approvals.length) html = hatch(approvals[0], approvals.length - 1);
  else if (state.term) html = termHTML();
  else if (state.modal) html = modalHTML(state.modal);
  const key = approvals.length ? `a${approvals[0].id}` : state.term ? `t${state.term.id}` : state.modal ? state.modal.key ?? state.modal.kind : "";
  layer.hidden = !html;
  // A redraw of the same layer keeps its inputs, focus and fuses: only its parts that change are updated.
  if (layer.dataset.key === key && key && !state.modal?.dirty) {
    updateLayer();
    return;
  }
  if (state.modal) state.modal.dirty = false;
  if (key.startsWith("a") && layer.dataset.shown !== key) {
    layer.dataset.shown = key;
    state.hatchShownAt = Date.now();
  }
  layer.dataset.key = key;
  layer.innerHTML = html;
  const focus = layer.querySelector("[autofocus]") ?? layer.querySelector(".rows .row, .types .type, input, button");
  focus?.focus();
}
// rerender redraws the open dialog from scratch.
function rerender() {
  if (state.modal) state.modal.dirty = true;
  renderLayer();
}

function updateLayer() {
  const out = $("layer").querySelector(".term");
  if (out && state.term) {
    const atBottom = out.scrollHeight - out.scrollTop - out.clientHeight < 8;
    out.textContent = state.term.output;
    if (atBottom) out.scrollTop = out.scrollHeight;
    const status = $("layer").querySelector("[data-term-status]");
    if (status) status.innerHTML = termStatus();
    const input = $("layer").querySelector("[data-term-input]");
    if (input) input.disabled = state.term.done;
    const close = $("layer").querySelector("[data-term-close]");
    if (close) close.textContent = state.term.done ? t("desktop.close") : t("desktop.cancel");
  }
}

function hatch(a, more) {
  const prod = a.production;
  const write = a.kind === "write";
  const remaining = Math.max(0, (new Date(a.expiresAt) - Date.now()) / 1000);
  const busy = state.answering.has(a.id) ? "disabled" : "";
  const deny = `<button class="btn ${prod ? "stop" : ""}" data-answer="${a.id}" data-approve="false" ${busy} ${prod ? "autofocus" : ""}>${esc(t("desktop.deny"))} <kbd>N</kbd></button>`;
  // Allowing takes a click: a key typed for another app while the request pops up must not allow it.
  const allowClass = prod ? "risky" : "go";
  const allow = write
    ? `<button class="btn ${allowClass}" data-answer="${a.id}" data-approve="true" ${busy}>${esc(t("ui.ssm_approval.allow_once"))}</button>
       <button class="btn ${prod ? "risky" : ""}" data-answer="${a.id}" data-approve="true" data-session="true" ${busy}>${esc(t("ui.ssm_approval.allow_session"))}</button>`
    : `<button class="btn ${allowClass}" data-answer="${a.id}" data-approve="true" ${busy}>${esc(t("desktop.allow"))}</button>`;
  return `<article class="hatch ${prod ? "prod" : ""}" role="alertdialog" aria-labelledby="hatch-target">
    <p class="who"><strong>${esc(a.agent || t("desktop.agent"))}</strong> ${esc(t(write ? "desktop.approval.wants_write" : "desktop.approval.wants"))}</p>
    <h2 id="hatch-target">${esc(a.target)}</h2>
    <p class="facts">${badgeKind(a.type)}${badgeEnv(a.environment, prod)}${a.profile ? `<span>${esc(a.profile)}</span>` : ""}${a.region ? `<span>${esc(a.region)}</span>` : ""}</p>
    ${write ? `<p class="tool">${esc(t("ui.approval.write_in", a.tool, a.session))}</p><pre class="detail sel">${esc(a.detail)}</pre>` : ""}
    ${a.writes && !write ? `<p class="writes">${esc(t("desktop.approval.writes"))}</p>` : ""}
    ${a.reason ? `<p class="reason">“${esc(a.reason)}”</p>` : ""}
    <div class="acts">${deny}${allow}<span class="exp" data-expires="${esc(a.expiresAt)}">${expires(a.expiresAt)}</span></div>
    ${more > 0 ? `<p class="more">${esc(plural(more, "desktop.approval.more"))}</p>` : ""}
    <div class="fuse"><i style="animation-duration:${remaining}s"></i></div>
  </article>`;
}
function expires(at) {
  const s = Math.max(0, Math.ceil((new Date(at) - Date.now()) / 1000));
  return t("desktop.approval.expires", `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`);
}
// HATCH_GUARD is how long a request ignores keys and clicks once shown: the window pops up while
// the user may be typing or clicking elsewhere.
const HATCH_GUARD = 1000;

async function answer(id, approve, forSession = false) {
  if (Date.now() - state.hatchShownAt < HATCH_GUARD || state.answering.has(id)) return;
  const write = (state.view.approvals ?? []).find((a) => a.id === id)?.kind === "write";
  state.answering.add(id);
  rerenderHatch();
  const done = await run(async () => {
    await api("Answer", id, approve, forSession);
    return true;
  });
  state.answering.delete(id);
  rerenderHatch();
  if (done) toast(!approve ? t("desktop.denied") : write ? t("ui.ssm_approval.allowed_write_runs") : t("desktop.allowed"));
}
function rerenderHatch() {
  $("layer").dataset.key = "";
  renderLayer();
}

function termStatus() {
  const s = state.term;
  if (!s.done) return `<span class="spin"></span> ${esc(t("desktop.term.running"))}`;
  return s.err ? `<span class="tone-bad">${esc(t("desktop.term.failed", s.err))}</span>` : `<span class="tone-ok">${esc(t("desktop.term.done"))}</span>`;
}
function termHTML() {
  const s = state.term;
  return `<div class="modal">
    <div class="m-head"><h2>${esc(t("desktop.term.title"))}</h2><p>${esc(s.purpose)}</p></div>
    <div class="m-body">
      <p class="term-cmd">$ ${esc(s.command)}</p>
      <div class="term">${esc(s.output)}</div>
      <form class="inline" data-term-form style="margin-top:10px">
        <input class="inp" data-term-input autofocus autocomplete="off" placeholder="${esc(t("desktop.term.placeholder"))}" ${s.done ? "disabled" : ""}>
        <button class="btn">${esc(t("desktop.term.send"))}</button>
      </form>
    </div>
    <div class="m-foot"><span class="grow" data-term-status>${termStatus()}</span><button class="btn" data-term-close>${esc(s.done ? t("desktop.close") : t("desktop.cancel"))}</button></div>
  </div>`;
}

function modalHTML(m) {
  switch (m.kind) {
    case "stop": return stopHTML(m);
    case "copy": return copyHTML(m);
    case "password": return passwordHTML(m);
    case "signin": return signinHTML(m);
    case "help": return helpHTML();
    case "stop-all": return stopAllHTML(m);
    case "settings": return settingsHTML(m);
    case "wizard": return wizardHTML(m);
    default: return "";
  }
}

function stopHTML(m) {
  const s = sessions().find((x) => x.id === m.id);
  if (!s) return "";
  const restart = s.copies?.find((c) => c.label === t("ui.ssm_copy.reconnect_command"));
  return `<div class="modal">
    <div class="m-head"><h2>${esc(t("ui.ssm_session_view.stop_this_session"))}</h2></div>
    <div class="m-body"><p>${badgeKind(s.kind)} <b>${esc(s.target)}</b><span class="dim">${esc(t("ui.session.on_address", s.address))}</span></p>
      ${restart ? `<p class="dim" style="margin-top:12px">${esc(t("ui.ssm_session_view.reconnect_later_with"))}</p><p class="mono sel">${esc(restart.value)}</p>` : ""}</div>
    <div class="m-foot"><span class="grow"></span><button class="btn" data-close>${esc(t("ui.ssm_session_view.cancel"))}</button>
      <button class="btn danger" data-confirm-stop="${s.id}" autofocus>${esc(t("ui.ssm_session_view.stop_session"))}</button></div>
  </div>`;
}

function copyHTML(m) {
  const s = sessions().find((x) => x.id === m.id);
  const items = s?.copies ?? [];
  return `<div class="modal">
    <div class="m-head"><h2>${esc(t("ui.ssm_copy.copy_to_clipboard"))}</h2><p>${esc(s?.target)}</p></div>
    <div class="m-body"><div class="rows">${items.map((c, i) => `<div class="row" data-copy="${i}" tabindex="0">
      <div class="l1"><kbd>${i + 1}</kbd><span class="name">${esc(c.label)}</span></div><div class="l2 mono">${esc(c.value)}</div></div>`).join("")}</div></div>
    <div class="m-foot"><span class="grow"></span><button class="btn" data-close>${esc(t("desktop.close"))}</button></div>
  </div>`;
}

function passwordHTML(m) {
  const s = sessions().find((x) => x.id === m.id);
  let body;
  if (m.loading) body = `<div class="loading"><span class="spin"></span>${esc(t("ui.password.reading_secrets").trim())}</div>`;
  else if (m.error) body = `<p class="m-err">${esc(m.error)}</p>`;
  else if (!m.creds?.length) body = `<p class="dim">${esc(t("ui.ssm_password.no_credentials_found"))}</p>`;
  else body = `<div class="rows">${m.creds.map((c, i) => `<div class="row" style="cursor:default">
      <div class="l1"><span class="name">${esc(c.label || t("ui.jumphost_flow_view.password"))}</span><span class="dim">${esc(c.user)}</span></div>
      <div class="l2 mono sel" style="white-space:pre-wrap">${m.shown?.[i] ? esc(c.password) : "••••••••••••"}</div>
      <div class="side-acts"><button class="btn small" data-reveal="${i}">${esc(m.shown?.[i] ? t("desktop.hide") : t("desktop.show"))}</button>
        <button class="btn small" data-copy-password="${i}">${esc(t("desktop.act.copy"))}</button></div></div>`).join("")}</div>`;
  const auth = s?.fields?.find((f) => f.label === t("ui.ssm_session_view.auth"));
  return `<div class="modal">
    <div class="m-head"><h2>${esc(m.creds?.length > 1 ? t("ui.password.title_plural") : t("ui.password.title"))}</h2><p>${esc(auth?.value ?? s?.target)}</p></div>
    <div class="m-body">${body}</div>
    <div class="m-foot"><span class="grow"></span><button class="btn" data-close>${esc(t("desktop.close"))}</button></div>
  </div>`;
}

function signinHTML(m) {
  const s = sessions().find((x) => x.id === m.id);
  const cands = s?.signIn?.candidates ?? [];
  return `<div class="modal">
    <div class="m-head"><h2>${esc(t("ui.ssm_signin.choose_database_credentials"))}</h2><p>${esc(t("ui.signin.checked_with", s?.target ?? ""))}</p></div>
    <div class="m-body">${cands.length ? `<div class="rows">${cands.map((c, i) => `<div class="row" data-choose="${c.index}" tabindex="0">
        <div class="l1"><kbd>${i + 1}</kbd><span class="name">${esc(c.label)}</span></div>
        ${c.failed ? `<div class="l2 tone-bad">✗ ${esc(c.failed)}</div>` : ""}</div>`).join("")}</div>`
      : `<p class="dim">${esc(t("desktop.signin.none"))}</p>`}</div>
    <div class="m-foot"><button class="btn ghost" data-retry-signin>${esc(t("desktop.signin.retry"))}</button><span class="grow"></span>
      <button class="btn" data-skip-signin>${esc(t("desktop.signin.skip"))}</button></div>
  </div>`;
}

function helpHTML() {
  const k = (key, label) => `<kbd>${esc(key)}</kbd><span>${esc(label)}</span>`;
  return `<div class="modal">
    <div class="m-head"><h2>${esc(t("desktop.help.title"))}</h2></div>
    <div class="m-body"><div class="keys">
      <h3>${esc(t("ui.ssm_session_view.sessions"))}</h3>
      ${k("N", t("ui.ssm_session_view.open_new_connection"))}
      ${k("R", t("ui.ssm_session_view.restart_ended_session_or"))}
      ${k("X", t("ui.ssm_session_view.stop_session_or_close"))}
      ${k("C", t("ui.ssm_session_view.copy_its_address_command"))}
      ${k("P", t("desktop.act.password"))}
      ${k("A", t("desktop.act.signin"))}
      ${k("⇧Q", t("ui.ssm_session_view.stop_every_session_and"))}
      ${k(",", t("desktop.settings"))}
      <h3>${esc(t("desktop.help.navigation"))}</h3>
      ${k("↑ ↓", t("desktop.help.move"))}
      ${k("1–9", t("desktop.help.jump"))}
      ${k("Tab", t("desktop.help.tab"))}
      ${k("G", t("desktop.help.follow"))}
      ${k("N / Esc", t("desktop.help.answer"))}
      ${k("Esc", t("desktop.close"))}
      ${k("?", t("desktop.help.title"))}
    </div></div>
    <div class="m-foot"><span class="grow"></span><button class="btn" data-close>${esc(t("desktop.close"))}</button></div>
  </div>`;
}

/* ---------- Session actions ---------- */

async function act(name) {
  const s = current();
  switch (name) {
    case "new": return openWizard();
    case "settings": return openSettings();
    case "stop-all":
      if (state.view.daemon) return;
      openModal({ kind: "stop-all", summary: await run(() => api("StopAllSummary")) ?? "" });
      return;
    case "follow":
      state.follow = true;
      return renderDetail();
  }
  if (!s) return;
  const a = s.actions || {};
  switch (name) {
    case "copy":
      if (s.copies?.length) openModal({ kind: "copy", id: s.id });
      break;
    case "password":
      if (!a.password) return toast(t("ui.ssm_password.this_session_does_not"));
      openModal({ kind: "password", id: s.id, loading: true, shown: [] });
      try {
        state.modal.creds = await api("Credentials", s.id);
      } catch (e) {
        state.modal.error = errText(e);
      }
      if (state.modal?.kind === "password") {
        state.modal.loading = false;
        rerender();
      }
      break;
    case "signin":
      if (!a.signIn) return;
      if (s.signIn?.candidates?.length) openModal({ kind: "signin", id: s.id });
      else await run(() => api("RetrySignIn", s.id));
      break;
    case "signin-aws":
      toast(t("desktop.signing_in", s.target));
      await run(() => api("SignInAWS", s.id));
      break;
    case "restart":
      if (a.signInAws) return act("signin-aws");
      if (!a.restart) return;
      if (active().some((x) => x.target === s.target && x.kind === s.kind && x.origin === s.origin)) {
        return toast(t("desktop.already_connected", s.target), true);
      }
      toast(t("desktop.restarting", s.target));
      await run(() => api("Restart", s.id));
      break;
    case "stop":
      if (a.stop) openModal({ kind: "stop", id: s.id });
      else if (a.remove) act("remove");
      break;
    case "remove":
      await run(() => api("Remove", s.id));
      break;
  }
}

async function copyText(label, value) {
  const ok = await run(() => api("Copy", value));
  if (ok !== undefined) toast(t("ui.copy.copied", label));
}

/* ---------- Events from the window ---------- */

document.addEventListener("click", async (e) => {
  const el = e.target.closest("[data-confirm-stop-all],[data-setting],[data-select],[data-act],[data-tab],[data-answer],[data-close],[data-confirm-stop],[data-copy],[data-reveal],[data-copy-password],[data-choose],[data-skip-signin],[data-retry-signin],[data-term-close],[data-w]");
  if (!el) return;
  const d = el.dataset;
  if (d.select) return select(Number(d.select));
  if (d.act) return act(d.act);
  if (d.tab) {
    state.tab = d.tab;
    state.follow = true;
    return renderDetail();
  }
  if (d.answer) return answer(Number(d.answer), d.approve === "true", d.session === "true");
  if ("close" in d) return closeModal();
  if (d.confirmStop) {
    closeModal();
    toast(t("desktop.stopping", current()?.target ?? ""));
    return run(() => api("Stop", Number(d.confirmStop)));
  }
  if (d.copy) {
    const s = sessions().find((x) => x.id === state.modal?.id);
    const item = s?.copies?.[Number(d.copy)];
    closeModal();
    if (item) copyText(item.label, item.value);
    return;
  }
  if (d.reveal) {
    state.modal.shown[Number(d.reveal)] = !state.modal.shown[Number(d.reveal)];
    return rerender();
  }
  if (d.copyPassword) {
    const c = state.modal.creds[Number(d.copyPassword)];
    return copyText(t("ui.password.label_of", t("ui.jumphost_flow_view.password"), c.label || c.user), c.password);
  }
  if (d.choose) {
    const id = state.modal.id;
    closeModal();
    return run(() => api("ChooseSignIn", id, Number(d.choose)));
  }
  if ("skipSignin" in d) {
    const id = state.modal.id;
    closeModal();
    return run(() => api("SkipSignIn", id));
  }
  if ("retrySignin" in d) {
    const id = state.modal.id;
    closeModal();
    return run(() => api("RetrySignIn", id));
  }
  if ("termClose" in d) {
    if (state.term && !state.term.done) await run(() => api("TermCancel"));
    state.term = null;
    return renderLayer();
  }
  if ("confirmStopAll" in d) {
    closeModal();
    return run(() => api("StopAll"));
  }
  if (d.setting !== undefined) return settingsClick(el, d);
  if (d.w) {
    e.stopPropagation();
    return wizardClick(el, d);
  }
});

document.addEventListener("submit", (e) => {
  e.preventDefault();
  if (e.target.matches("[data-term-form]")) {
    const input = e.target.querySelector("input");
    const line = input.value;
    input.value = "";
    state.term.output += "\n";
    run(() => api("TermInput", line));
    return;
  }
  if (e.target.matches("[data-wform]")) wizardSubmit(e.target);
  if (e.target.matches("[data-sform]")) settingSave();
});

document.addEventListener("input", (e) => {
  if (e.target.matches("[data-wfilter]")) wizardFilter(e.target.value);
  if (e.target.matches("[data-wfield]")) wizardField(e.target);
  if (e.target.matches("[data-svalue]")) settingInput(e.target.value);
});
document.addEventListener("change", (e) => {
  if (e.target.matches("[data-svalue]")) settingInput(e.target.value);
  if (e.target.matches("[data-wfield]")) wizardField(e.target);
});

document.addEventListener("keydown", (e) => {
  const typing = e.target.matches("input, textarea, select");
  const approvals = state.view.daemon ? [] : state.view.approvals ?? [];
  if (approvals.length) {
    // Only denying has keys: N or Esc. Enter presses the focused button, Deny at first.
    if (Date.now() - state.hatchShownAt < HATCH_GUARD) {
      e.preventDefault();
      return;
    }
    if (!typing && (e.key === "n" || e.key === "N" || e.key === "Escape")) answer(approvals[0].id, false);
    return;
  }
  if (state.term) {
    if (e.key === "Escape" && state.term.done) {
      state.term = null;
      renderLayer();
    }
    return;
  }
  if (state.modal) {
    if (e.key === "Escape") {
      if (state.modal.kind === "wizard" && wizardBack()) return;
      if (state.modal.kind === "signin") run(() => api("SkipSignIn", state.modal.id));
      closeModal();
      return;
    }
    if (typing) return;
    const n = Number(e.key);
    if (n >= 1 && n <= 9) {
      const target = $("layer").querySelectorAll("[data-copy], [data-choose]")[n - 1];
      target?.click();
    }
    if (state.modal.kind === "wizard") wizardKey(e);
    return;
  }
  if (typing || e.metaKey || e.ctrlKey || e.altKey) return;
  const list = ordered();
  const at = list.findIndex((s) => s.id === state.selected);
  const key = e.key.toLowerCase();
  if (key === "arrowdown" || key === "arrowup") {
    e.preventDefault();
    const next = list[Math.min(list.length - 1, Math.max(0, at + (key === "arrowdown" ? 1 : -1)))];
    if (next) select(next.id);
    return;
  }
  if (/^[1-9]$/.test(key) && list[Number(key) - 1]) return select(list[Number(key) - 1].id);
  if (key === "tab") {
    e.preventDefault();
    if (current()?.hasMcp) {
      state.tab = state.tab === "logs" ? "mcp" : "logs";
      state.follow = true;
      renderDetail();
    }
    return;
  }
  if (e.key === "Q") return act("stop-all");
  if (e.key === ",") return act("settings");
  const map = { n: "new", c: "copy", p: "password", a: "signin", r: "restart", x: "stop", g: "follow" };
  if (map[key]) return act(map[key]);
  if (key === "?") openModal({ kind: "help" });
});

/* ---------- Daemon events ---------- */

function applyView(v) {
  state.connected = !v.daemon;
  state.view = v;
  const ids = new Set(sessions().map((s) => s.id));
  for (const id of state.logs.keys()) if (!ids.has(id)) state.logs.delete(id);
  if (!current()) {
    const first = ordered()[0];
    state.selected = first ? first.id : 0;
    if (first) select(first.id);
  }
  renderTop();
  renderSide();
  renderDetail();
  // The sign-in choice opens by itself when the selected session waits for one, as in the TUI.
  const s = current();
  if (s && s.choosing && !state.modal && state.autoSignIn !== s.id) {
    state.autoSignIn = s.id;
    openModal({ kind: "signin", id: s.id });
  }
  renderLayer();
}

Events.On("airlock:view", (e) => applyView(e.data));
Events.On("airlock:lines", (e) => {
  const { id, lines, reset } = e.data;
  if (reset || !state.logs.has(id)) {
    state.logs.set(id, [...(lines ?? [])]);
    if (id === state.selected) renderDetail();
    return;
  }
  state.logs.get(id).push(...(lines ?? []));
  appendLines(id, lines ?? []);
});
// A database rejected a session's password: its review opens again, password empty, as in the TUI,
// unless the window is busy with something else or shows another session.
Events.On("airlock:rejected", async (e) => {
  const r = e.data;
  if (state.modal || state.selected !== r.id) return;
  if (r.kind === "direct") {
    openModal({ kind: "wizard", step: "loading", history: [], filter: "", cursor: 0, type: "direct", direct: r.name });
    go("direct-review", false);
    state.modal.rejected = r.reason;
    return;
  }
  const docker = await run(() => wiz("Dockers"));
  const c = (docker?.[0] ?? []).find((x) => x.name === r.name);
  if (!c) return toast(t("ui.signin.docker_again", r.name), true);
  openModal({ kind: "wizard", step: "loading", history: [], filter: "", cursor: 0, type: "docker", docker: c, writesLocked: docker[1], mcpOff: docker[2] });
  go("docker-review", false);
  state.modal.error = r.reason;
  rerender();
});

Events.On("airlock:term", (e) => {
  const ev = e.data;
  if (ev.command !== undefined && ev.command !== "") {
    state.term = { id: ev.id, purpose: ev.purpose, command: ev.command, output: "", done: false, err: "" };
  } else if (state.term && state.term.id === ev.id) {
    if (ev.output) state.term.output += ev.output;
    if (ev.done) Object.assign(state.term, { done: true, err: ev.err || "" });
  }
  renderLayer();
});

// Clocks tick in place: a redraw would drop the focus and restart the fuses.
setInterval(() => {
  document.querySelectorAll("[data-expires]").forEach((n) => (n.textContent = expires(n.dataset.expires)));
  for (const n of document.querySelectorAll("[data-uptime]")) {
    const s = sessions().find((x) => x.id === Number(n.dataset.uptime));
    if (s) n.textContent = uptime(s.startedAt, s.endedAt);
  }
}, 1000);

/* ---------- Wizard ---------- */

// The wizard walks the TUI's steps: saved connections, type, profile, region, target (or a search of
// every type), review; direct databases and Docker containers have their own lists and reviews. Each
// step keeps its data in m (the open dialog); back returns to the previous step.

const PROJECT = "airlock.projectDir";
function projectDir() {
  try {
    return localStorage.getItem(PROJECT) ?? "";
  } catch {
    return "";
  }
}
function setProjectDir(dir) {
  try {
    localStorage.setItem(PROJECT, dir);
  } catch {
    /* the folder is only remembered when storage works */
  }
}

async function openWizard() {
  if (state.view.daemon) return;
  openModal({ kind: "wizard", step: "loading", history: [], filter: "", cursor: 0 });
  try {
    const start = await wiz("Start");
    Object.assign(state.modal, { start, profile: start.defaultProfile, region: "" });
    go(start.saved?.length ? "saved" : "type", false);
  } catch (e) {
    Object.assign(state.modal, { step: "error", error: errText(e) });
    rerender();
  }
}

// go moves the wizard to step; push records the current one for back.
function go(step, push = true) {
  const m = state.modal;
  if (!m || m.kind !== "wizard") return;
  if (push && m.step !== "loading" && m.step !== "error") m.history.push(m.step);
  Object.assign(m, { step, filter: "", cursor: 0, error: "", fieldErr: {} });
  m.key = `wizard-${step}-${m.history.length}`;
  rerender();
  load(step);
}
function wizardBack() {
  const m = state.modal;
  if (!m?.history.length || m.busy) return false;
  const step = m.history.pop();
  Object.assign(m, { step, filter: "", cursor: 0, error: "", fieldErr: {} });
  m.key = `wizard-${step}-${m.history.length}`;
  rerender();
  return true;
}

// load fetches the data a step shows, once it is on screen.
async function load(step) {
  const m = state.modal;
  const call = async (fn) => {
    m.loading = true;
    rerender();
    try {
      await fn();
    } catch (e) {
      m.error = errText(e);
    }
    m.loading = false;
    if (state.modal === m) rerender();
  };
  switch (step) {
    case "find":
      return findSaved();
    case "profile":
      if (!m.profiles) await call(async () => (m.profiles = await wiz("Profiles")));
      m.cursor = Math.max(0, (m.profiles ?? []).findIndex((p) => p.name === m.profile));
      rerender();
      break;
    case "targets":
      await call(async () => {
        if (!m.region) m.region = await wiz("Region", m.profile);
        if (!m.region) {
          m.error = t("ui.jumphost_flow.no_aws_region_set");
          m.targets = [];
          return;
        }
        m.targets = await wiz("Targets", m.type, m.profile, m.region);
      });
      break;
    case "search":
      await call(async () => {
        if (!m.region) m.region = await wiz("Region", m.profile);
        const r = await wiz("Search", m.profile, m.region);
        Object.assign(m, { targets: r.targets, region: r.region, failures: r.failures });
      });
      break;
    case "review":
      await call(async () => {
        const r = await wiz("Review", m.target);
        m.review = r;
        m.form = { port: String(r.port || ""), method: r.method, user: r.user ?? "", password: "", secretArn: r.secretArn ?? "", secretName: r.secretName ?? "", remember: r.remember, writes: r.writes, projectDir: projectDir() };
      });
      break;
    case "secrets":
      await call(async () => (m.secrets = await wiz("Secrets", m.target)));
      break;
    case "directs":
      await call(async () => (m.directs = await wiz("Directs")));
      break;
    case "direct-form":
      if (!m.directOptions) await call(async () => (m.directOptions = await wiz("DirectOptions")));
      break;
    case "direct-review":
      await call(async () => {
        m.review = await wiz("DirectReview", m.direct);
        m.form = { password: "", remember: m.review.remember, writes: m.review.writes, projectDir: projectDir() };
        if (m.rejected) m.error = m.rejected;
      });
      break;
    case "dockers":
      await call(async () => {
        const [rows, locked, mcpOff] = await wiz("Dockers");
        m.dockers = rows ?? [];
        m.writesLocked = locked;
        m.mcpOff = mcpOff;
      });
      break;
    case "docker-review":
      m.form = { password: "", writes: !m.writesLocked && !m.mcpOff, projectDir: projectDir() };
      rerender();
      break;
  }
}

const filtered = (rows, text, fields) => {
  const words = text.toLowerCase().split(/\s+/).filter(Boolean);
  return rows.filter((r) => words.every((w) => fields.some((f) => String(r[f] ?? "").toLowerCase().includes(w))));
};

function wizardTitle(m) {
  const map = {
    saved: t("desktop.w.saved"), type: t("desktop.w.type"), profile: t("desktop.w.profile"), region: t("desktop.w.region"),
    targets: t("desktop.w.target"), search: t("desktop.w.search"), review: t("desktop.w.review"), secrets: t("desktop.w.secret"),
    directs: t("ui.card.direct.title"), "direct-form": m.edit ? t("desktop.w.direct_edit") : t("desktop.w.direct_add"),
    "direct-review": t("desktop.w.review"), dockers: t("ui.card.docker.title"), "docker-review": t("desktop.w.review"),
  };
  return map[m.step] ?? t("desktop.new");
}

// context shows what is chosen so far.
function wizardContext(m) {
  const parts = [];
  const typeCard = m.start?.types?.find((x) => x.name === m.type);
  if (typeCard) parts.push(`<b>${esc(typeCard.title)}</b>`);
  if (["targets", "search", "review", "secrets", "region"].includes(m.step) && m.type !== "direct" && m.type !== "docker") {
    if (m.profile) parts.push(`<span>${esc(m.profile)}</span>`);
    if (m.region) parts.push(`<span>${esc(m.region)}</span>`);
  }
  if (["review", "secrets", "direct-review", "docker-review"].includes(m.step) && (m.target?.name || m.direct || m.docker?.name)) {
    parts.push(`<b>${esc(m.target?.name || m.direct || m.docker?.name)}</b>`);
  }
  return parts.length ? `<div class="steps">${parts.join("<span>›</span>")}</div>` : "";
}

function wizardHTML(m) {
  let body = "";
  let foot = "";
  const back = m.history.length ? `<button class="btn ghost" data-w="back">← ${esc(t("desktop.back"))}</button>` : "";
  const loading = (text) => `<div class="loading"><span class="spin"></span>${esc(text ?? t("desktop.loading"))}</div>`;
  const err = m.error ? `<p class="m-err">${esc(m.error)}</p>` : "";
  switch (m.step) {
    case "loading":
    case "find":
      body = loading();
      break;
    case "error":
      body = err;
      break;
    case "saved":
      body = savedHTML(m);
      foot = `<button class="btn" data-w="search-start">${esc(t("desktop.w.search_all"))}</button><span class="grow"></span><button class="btn primary" data-w="to-type">${esc(t("desktop.w.new"))}</button>`;
      break;
    case "type":
      body = `${err}<div class="types">${(m.start?.types ?? []).map((c) => `<button class="type" data-w="type" data-v="${esc(c.name)}"><b>${esc(c.title)}</b><span>${esc(c.desc)}</span></button>`).join("")}</div>`;
      foot = `${back}<span class="grow"></span><button class="btn" data-w="search-start">${esc(t("desktop.w.search_all"))}</button>`;
      break;
    case "profile":
      body = m.loading ? loading() : `${err}${filterInput(t("desktop.w.filter_profiles"))}<div class="rows">${filtered(m.profiles ?? [], m.filter, ["name", "description", "env"]).map((p) => `
        <div class="row ${p.name === m.profile ? "on" : ""}" data-w="profile" data-v="${esc(p.name)}" tabindex="0">
          <div class="l1"><span class="name">${esc(p.name)}</span>${badgeEnv(p.env, p.prod)}</div><div class="l2">${esc(p.description)}</div></div>`).join("")}</div>`;
      foot = back;
      break;
    case "region":
      body = `${filterInput(t("desktop.w.filter_regions"))}<div class="rows">${regionRows(m)}</div>`;
      foot = back;
      break;
    case "targets":
    case "search":
      body = m.loading ? loading(t("desktop.w.listing", m.region || "…")) : `${err}${m.failures ? `<p class="m-warn">${esc(m.failures)}</p>` : ""}${(m.targets ?? []).length ? filterInput(t("desktop.w.filter_targets")) : ""}<div class="rows">${filtered(m.targets ?? [], m.filter, ["name", "description", "type"]).map((r, i) => `
        <div class="row" data-w="target" data-v="${(m.targets ?? []).indexOf(r)}" tabindex="0">
          <div class="l1">${m.step === "search" ? badgeKind(r.type) : ""}<span class="name">${esc(r.name)}</span>${r.connected ? `<span class="badge agent">${esc(t("desktop.w.connected"))}</span>` : ""}</div><div class="l2">${esc(r.description)}</div></div>`).join("")}</div>`;
      foot = `${back}<span class="grow"></span><button class="btn" data-w="to-region">${esc(t("desktop.w.change_region"))}</button>`;
      break;
    case "review":
      body = m.loading ? loading(t("desktop.w.preparing")) : reviewHTML(m);
      foot = `${back}<span class="grow"></span>${m.opening ? `<span class="dim"><span class="spin"></span> ${esc(t("desktop.w.opening"))}</span>` : ""}<button class="btn primary" data-w="open" ${m.loading || m.opening || !m.review ? "disabled" : ""}>${esc(t("desktop.w.connect"))}</button>`;
      break;
    case "secrets":
      body = m.loading ? loading() : `${err}${filterInput(t("desktop.w.filter_secrets"))}<div class="rows">${filtered(m.secrets ?? [], m.filter, ["name", "description"]).map((s) => `
        <div class="row" data-w="secret" data-v="${esc(s.arn)}" data-name="${esc(s.name)}" tabindex="0">
          <div class="l1"><span class="name">${esc(s.name)}</span>${s.linked ? `<span class="badge agent">${esc(t("desktop.w.linked"))}</span>` : ""}</div><div class="l2">${esc(s.description)}</div></div>`).join("")}</div>`;
      foot = back;
      break;
    case "directs":
      body = m.loading ? loading() : `${err}<div class="rows">${(m.directs ?? []).map((d) => `
        <div class="row" data-w="direct" data-v="${esc(d.name)}" tabindex="0">
          <div class="l1"><span class="name">${esc(d.name)}</span>${badgeEnv(d.env, d.prod)}${d.connected ? `<span class="badge agent">${esc(t("desktop.w.connected"))}</span>` : ""}</div>
          <div class="l2">${esc([d.engine, `${d.host}${d.port ? ":" + d.port : ""}`, d.database].filter(Boolean).join(" · "))}</div>
          <div class="side-acts"><button class="btn small" data-w="direct-edit" data-v="${esc(d.name)}">${esc(t("desktop.w.edit"))}</button>
            <button class="btn small ${m.confirming === `delete-${d.name}` ? "danger" : "ghost"}" data-w="direct-delete" data-v="${esc(d.name)}">${esc(m.confirming === `delete-${d.name}` ? t("desktop.w.confirm_delete") : t("desktop.w.delete"))}</button></div></div>`).join("") || `<p class="dim">${esc(t("desktop.w.no_direct"))}</p>`}</div>`;
      foot = `${back}<span class="grow"></span><button class="btn primary" data-w="direct-add">${esc(t("desktop.w.direct_add"))}</button>`;
      break;
    case "direct-form":
      body = m.loading ? loading() : directFormHTML(m);
      foot = `${back}<span class="grow"></span><button class="btn primary" data-w="direct-save">${esc(t("desktop.w.save"))}</button>`;
      break;
    case "direct-review":
    case "docker-review":
      body = m.loading ? loading(t("desktop.w.preparing")) : passwordReviewHTML(m);
      foot = `${back}<span class="grow"></span>${m.opening ? `<span class="dim"><span class="spin"></span> ${esc(t("desktop.w.opening"))}</span>` : ""}<button class="btn primary" data-w="open" ${m.loading || m.opening ? "disabled" : ""}>${esc(t("desktop.w.connect"))}</button>`;
      break;
    case "dockers":
      body = m.loading ? loading() : `${err}<div class="rows">${(m.dockers ?? []).map((c, i) => `
        <div class="row ${c.problem ? "disabled" : ""}" data-w="docker" data-v="${i}" tabindex="0">
          <div class="l1">${badgeKind(c.cache ? "cache" : "db")}<span class="name">${esc(c.name)}</span>${c.connected ? `<span class="badge agent">${esc(t("desktop.w.connected"))}</span>` : ""}</div>
          <div class="l2 ${c.problem ? "tone-bad" : ""}">${esc(c.problem || c.description)}</div></div>`).join("") || `<p class="dim">${esc(t("desktop.w.no_docker"))}</p>`}</div>`;
      foot = `${back}<span class="grow"></span><button class="btn" data-w="docker-reload">${esc(t("desktop.w.reload"))}</button>`;
      break;
  }
  return `<div class="modal wide">
    <div class="m-head"><h2>${esc(wizardTitle(m))}</h2>${wizardContext(m)}</div>
    <div class="m-body">${body}</div>
    <div class="m-foot">${foot || "<span class='grow'></span>"}<button class="btn ghost" data-close>${esc(t("desktop.cancel"))}</button></div>
  </div>`;
}

const filterInput = (placeholder) => `<input class="filter" data-wfilter placeholder="${esc(placeholder)}" autofocus autocomplete="off">`;

function regionRows(m) {
  const rows = filtered(m.start?.regions ?? [], m.filter, ["code", "name", "keywords"]);
  const typed = m.filter.trim().toLowerCase();
  const custom = typed && /^[a-z]{2}(-[a-z]+)+-\d$/.test(typed) && !rows.some((r) => r.code === typed)
    ? `<div class="row" data-w="region" data-v="${esc(typed)}" tabindex="0"><div class="l1"><span class="name">${esc(typed)}</span></div></div>` : "";
  return custom + rows.map((r) => `<div class="row ${r.code === m.region ? "on" : ""}" data-w="region" data-v="${esc(r.code)}" tabindex="0">
    <div class="l1"><span class="name">${esc(r.code)}</span></div><div class="l2">${esc(r.name)}</div></div>`).join("");
}

function savedHTML(m) {
  const s = m.start;
  const rows = (s.saved ?? []).map((c, i) => {
    const where = c.type === "direct" ? [c.host, c.targetMissing ? t("ui.hint.definition_removed") : ""] : [c.profile + (c.profileMissing ? ` (${t("desktop.w.missing")})` : ""), c.region];
    return `<div class="row" data-w="saved" data-v="${i}" tabindex="0">
      <div class="l1">${badgeKind(c.type)}<span class="name">${esc(c.name)}</span>${badgeEnv(c.env, c.prod)}${c.connected ? `<span class="badge agent">${esc(t("desktop.w.connected"))}</span>` : ""}</div>
      <div class="l2">${esc([...where, ago(c.updatedAt)].filter(Boolean).join(" · "))}</div>
      <div class="side-acts"><button class="btn small ${m.confirming === `forget-${i}` ? "danger" : "ghost"}" data-w="forget" data-v="${i}">${esc(m.confirming === `forget-${i}` ? t("desktop.w.confirm_forget") : t("desktop.w.forget"))}</button></div></div>`;
  }).join("");
  return `${m.error ? `<p class="m-err">${esc(m.error)}</p>` : ""}${s.savedErr ? `<p class="m-warn">${esc(s.savedErr)}</p>` : ""}<div class="rows">${rows}</div>`;
}

function ferr(m, field) {
  const msg = m.fieldErr?.[field];
  return msg ? `<p class="ferr">${esc(msg)}</p>` : "";
}

function projectField(m) {
  return `<label class="k">${esc(t("desktop.w.project"))}</label>
    <div class="inline"><input class="inp" data-wfield="projectDir" value="${esc(m.form.projectDir)}" placeholder="${esc(t("desktop.w.project_none"))}"><button class="btn small" type="button" data-w="pick-project">${esc(t("desktop.w.choose"))}</button></div>
    <p class="hint">${esc(t("desktop.w.project_hint"))}</p>`;
}

function writesField(m, locked, applies = true) {
  // mcp.enabled false: no MCP at all, so no row (m.review for AWS and direct, m.mcpOff for Docker).
  if (m.review?.mcpOff || m.mcpOff) return "";
  if (!applies) return `<label class="k">MCP</label><span class="dim">${esc(t("desktop.w.read_only"))}</span>`;
  return `<label class="k">MCP</label><label class="check"><input type="checkbox" data-wfield="writes" ${m.form.writes ? "checked" : ""} ${locked ? "disabled" : ""}>${esc(t("desktop.w.writes"))}</label>
    ${locked ? `<p class="hint">${esc(t("desktop.w.writes_locked"))}</p>` : ""}`;
}

function reviewHTML(m) {
  const r = m.review;
  if (!r) return m.error ? `<p class="m-err">${esc(m.error)}</p>` : "";
  const f = m.form;
  const method = (r.methods ?? []).find((x) => x.name === f.method);
  const fields = method?.fields ?? [];
  let html = `${m.error ? `<p class="m-err">${esc(m.error)}</p>` : ""}<form class="form" data-wform>`;
  if (!r.apiOnly) {
    html += `<label class="k">${esc(t("ui.jumphost_flow_view.port"))}</label><input class="inp ${m.fieldErr?.port ? "bad" : ""}" data-wfield="port" value="${esc(f.port)}" inputmode="numeric" style="max-width:120px" autofocus>${ferr(m, "port")}`;
  }
  if (r.methods?.length) {
    html += `<label class="k">${esc(t("ui.jumphost_flow_view.sign_in"))}</label><div class="seg">${r.methods.map((x) => `<button type="button" class="${x.name === f.method ? "on" : ""}" data-w="method" data-v="${esc(x.name)}">${esc(x.label)}</button>`).join("")}</div>`;
  }
  if (fields.includes("secret")) {
    html += `<label class="k">${esc(t("ui.signin.secret"))}</label><div class="inline"><span class="${f.secretName ? "" : "dim"}">${esc(f.secretName || t("desktop.w.no_secret"))}</span><button class="btn small" type="button" data-w="pick-secret">${esc(t("desktop.w.pick_secret"))}</button></div>${ferr(m, "secret")}`;
  }
  if (fields.includes("user")) {
    html += `<label class="k">${esc(t("ui.jumphost_flow_view.user"))}</label><input class="inp ${m.fieldErr?.user ? "bad" : ""}" data-wfield="user" value="${esc(f.user)}" list="wiz-users" autocomplete="off">
      <datalist id="wiz-users">${(r.users ?? []).map((u) => `<option value="${esc(u)}">`).join("")}</datalist>${ferr(m, "user")}`;
  }
  if (fields.includes("password")) {
    const saved = r.passwordSaved && f.user === r.user;
    html += `<label class="k">${esc(t("ui.jumphost_flow_view.password"))}</label><input class="inp ${m.fieldErr?.password ? "bad" : ""}" type="password" data-wfield="password" value="${esc(f.password)}" placeholder="${esc(saved ? t("desktop.w.password_saved") : "")}" autocomplete="off">${ferr(m, "password")}`;
  }
  if (fields.includes("remember")) {
    html += `<span></span><label class="check"><input type="checkbox" data-wfield="remember" ${f.remember ? "checked" : ""}>${esc(t("desktop.w.remember"))}</label>`;
  }
  html += writesField(m, r.writesLocked, r.writesApply || r.apiOnly && m.target.type !== "logs");
  html += projectField(m);
  return html + `</form>`;
}

function passwordReviewHTML(m) {
  const docker = m.step === "docker-review";
  const r = docker ? { user: m.docker.user, writesLocked: m.writesLocked, keychainAvailable: false } : m.review;
  if (!r) return m.error ? `<p class="m-err">${esc(m.error)}</p>` : "";
  const f = m.form;
  const known = docker ? m.docker.passwordKnown : r.passwordSaved;
  let html = `${m.error ? `<p class="m-err">${esc(m.error)}</p>` : ""}${r.warning && !f.writes ? `<p class="m-warn">${esc(r.warning)}</p>` : ""}<form class="form" data-wform>
    <label class="k">${esc(t("ui.jumphost_flow_view.user"))}</label><span class="mono">${esc(r.user)}</span>
    <label class="k">${esc(t("ui.jumphost_flow_view.password"))}</label><input class="inp ${m.fieldErr?.password ? "bad" : ""}" type="password" data-wfield="password" value="${esc(f.password)}" placeholder="${esc(known ? (docker ? t("desktop.w.password_container") : t("desktop.w.password_saved")) : "")}" autocomplete="off" autofocus>${ferr(m, "password")}`;
  if (!docker && r.keychainAvailable) {
    html += `<span></span><label class="check"><input type="checkbox" data-wfield="remember" ${f.remember ? "checked" : ""}>${esc(t("desktop.w.remember"))}</label>`;
  }
  html += writesField(m, r.writesLocked);
  html += projectField(m);
  return html + `</form>`;
}

function directFormHTML(m) {
  const o = m.directOptions;
  if (!o) return m.error ? `<p class="m-err">${esc(m.error)}</p>` : "";
  const d = m.dform;
  const select = (field, values, label) => `<select class="inp" data-wfield="${field}">${values.map((v) => `<option value="${esc(v)}" ${v === d[field] ? "selected" : ""}>${esc(label(v))}</option>`).join("")}</select>`;
  const input = (field, extra = "") => `<input class="inp ${m.fieldErr?.[field] ? "bad" : ""}" data-wfield="${field}" value="${esc(d[field] ?? "")}" autocomplete="off" ${extra}>`;
  return `${m.error ? `<p class="m-err">${esc(m.error)}</p>` : ""}<form class="form" data-wform>
    <label class="k">${esc(t("desktop.w.name"))}</label>${input("name", 'placeholder="legacy-billing" autofocus')}${ferr(m, "name")}
    <label class="k">${esc(t("desktop.w.engine"))}</label>${select("engine", o.engines, (v) => v)}
    <label class="k">${esc(t("desktop.w.host"))}</label>${input("host")}${ferr(m, "host")}
    <label class="k">${esc(t("ui.jumphost_flow_view.port"))}</label>${input("port", `inputmode="numeric" placeholder="${esc(String(o.defaultPorts[d.engine] ?? ""))}" style="max-width:120px"`)}${ferr(m, "port")}
    <label class="k">${esc(t("desktop.w.database"))}</label>${input("database")}${ferr(m, "database")}
    <label class="k">${esc(t("ui.jumphost_flow_view.user"))}</label>${input("user", 'placeholder="app_ro"')}${ferr(m, "user")}
    <label class="k">TLS</label>${select("tls", o.tls, (v) => v || "require")}${ferr(m, "tls")}
    <label class="k">${esc(t("desktop.w.environment"))}</label>${select("environment", o.environments, (v) => v || t("desktop.w.none"))}${ferr(m, "environment")}
  </form>`;
}

function wizardFilter(text) {
  const m = state.modal;
  m.filter = text;
  const rows = $("layer").querySelector(".rows");
  if (!rows) return;
  const html = wizardHTML(m);
  const tmp = document.createElement("div");
  tmp.innerHTML = html;
  rows.innerHTML = tmp.querySelector(".rows")?.innerHTML ?? "";
}

function wizardField(el) {
  const m = state.modal;
  const target = m.step === "direct-form" ? (m.dform ??= {}) : (m.form ??= {});
  const name = el.dataset.wfield;
  target[name] = el.type === "checkbox" ? el.checked : el.value;
  if (name === "projectDir") setProjectDir(el.value.trim());
  if (m.step === "direct-form" && name === "engine") rerender();
  if ((m.step === "direct-review") && name === "writes") rerender();
}

function wizardKey(e) {
  const rows = [...$("layer").querySelectorAll(".rows .row:not(.disabled), .types .type")];
  if (!rows.length) return;
  const at = rows.indexOf(document.activeElement);
  if (e.key === "ArrowDown" || e.key === "ArrowUp") {
    e.preventDefault();
    rows[Math.min(rows.length - 1, Math.max(0, at + (e.key === "ArrowDown" ? 1 : -1)))].focus();
  }
  if (e.key === "Enter" && at >= 0) rows[at].click();
}

async function wizardClick(el, d) {
  const m = state.modal;
  const v = d.v;
  switch (d.w) {
    case "back": return wizardBack();
    case "to-type": return go("type");
    case "search-start":
      m.mode = "search";
      m.type = "";
      return go("profile");
    case "type":
      m.mode = "new";
      m.type = v;
      if (v === "direct") return go("directs");
      if (v === "docker") return go("dockers");
      return go("profile");
    case "profile":
      if (m.profile !== v) m.region = "";
      m.profile = v;
      return go(m.mode === "search" ? "search" : m.recent ? "find" : "targets");
    case "to-region": return go("region");
    case "region":
      m.region = v;
      wizardBack();
      return load(m.step);
    case "target": {
      const r = m.targets[Number(v)];
      m.target = { type: r.type, name: r.name, profile: m.profile, region: m.region, engine: r.engine, cacheAuth: r.cacheAuth, iamAuth: r.iamAuth };
      m.type = r.type;
      return go("review");
    }
    case "saved": return openSaved(m.start.saved[Number(v)]);
    case "forget": {
      // A second click confirms: the webview has no confirmation dialog.
      if (m.confirming !== `forget-${v}`) {
        m.confirming = `forget-${v}`;
        return rerender();
      }
      const c = m.start.saved[Number(v)];
      m.confirming = "";
      await run(() => wiz("Forget", c.account, c.region, c.type, c.name));
      m.start = await wiz("Start");
      return rerender();
    }
    case "method":
      m.form.method = v;
      if (v !== "password") Object.assign(m.form, { password: "", remember: false });
      return rerender();
    case "pick-secret": return go("secrets");
    case "secret":
      Object.assign(m.form, { secretArn: v, secretName: d.name });
      return wizardBack();
    case "pick-project": {
      const dir = await run(() => Dialogs.OpenFile({ CanChooseDirectories: true, CanChooseFiles: false, CanCreateDirectories: true, Title: t("desktop.w.project") }));
      if (dir) {
        m.form.projectDir = dir;
        setProjectDir(dir);
        rerender();
      }
      return;
    }
    case "open": return wizardSubmit();
    case "direct": {
      const row = m.directs.find((x) => x.name === v);
      if (row?.connected) return switchTo("direct", v);
      m.direct = v;
      return go("direct-review");
    }
    case "direct-add":
      m.edit = "";
      m.dform = { engine: "postgres", tls: "", environment: "", name: "", host: "", port: "", database: "", user: "" };
      return go("direct-form");
    case "direct-edit": {
      const row = m.directs.find((x) => x.name === v);
      m.edit = v;
      m.dform = { name: row.name, engine: row.engine, host: row.host, port: row.port ? String(row.port) : "", database: row.database ?? "", user: row.user, tls: row.tls ?? "", environment: row.environment ?? "" };
      return go("direct-form");
    }
    case "direct-delete":
      if (m.confirming !== `delete-${v}`) {
        m.confirming = `delete-${v}`;
        return rerender();
      }
      m.confirming = "";
      await run(() => wiz("DeleteDirect", v));
      return load("directs");
    case "direct-save": return wizardSubmit();
    case "docker": {
      const c = m.dockers[Number(v)];
      if (c.problem) return;
      if (c.connected) return switchTo(c.cache ? "docker-cache" : "docker", c.name);
      m.docker = c;
      return go("docker-review");
    }
    case "docker-reload": return load("dockers");
  }
}

// switchTo shows the running session of a target instead of opening it again, as the TUI does.
function switchTo(kind, name) {
  const s = active().find((x) => x.target === name && (x.kind === kind || kind.startsWith("docker") && x.kind.startsWith("docker")));
  closeModal();
  if (s) select(s.id);
}

// openSaved opens a saved connection: its review, after checking the target still exists.
async function openSaved(c) {
  const m = state.modal;
  if (c.connected) return switchTo(c.type, c.name);
  m.type = c.type;
  if (c.type === "direct") {
    m.direct = c.name;
    return go("direct-review");
  }
  m.region = c.region;
  m.saved = c;
  if (c.profileMissing || !c.profile) {
    m.recent = true;
    m.mode = "new";
    return go("profile");
  }
  m.profile = c.profile;
  return go("find");
}

// The find step looks a saved target up again before its review (startLookup).
async function findSaved() {
  const m = state.modal;
  const c = m.saved;
  m.loading = true;
  rerender();
  try {
    const r = await wiz("Find", c.type, c.name, m.profile, c.region, c.account);
    m.target = { type: c.type, name: c.name, profile: m.profile, region: c.region, engine: r.engine, cacheAuth: r.cacheAuth, iamAuth: r.iamAuth };
    m.recent = false;
    m.loading = false;
    // The review comes back to the step before the lookup, not to the lookup.
    m.step = m.history.pop() ?? "saved";
    go("review");
  } catch (e) {
    m.loading = false;
    m.step = m.history.pop() ?? "saved";
    m.key = `wizard-${m.step}-${m.history.length}`;
    m.error = errText(e);
    rerender();
  }
}

async function wizardSubmit() {
  const m = state.modal;
  if (!m || m.opening) return;
  m.fieldErr = {};
  m.error = "";
  if (m.step === "direct-form") {
    try {
      await wiz("SaveDirect", { previousName: m.edit, ...m.dform });
      wizardBack();
      return load("directs");
    } catch (e) {
      const field = errField(e);
      if (field) m.fieldErr = { [field]: errText(e) };
      else m.error = errText(e);
      return rerender();
    }
  }
  if (!["review", "direct-review", "docker-review"].includes(m.step)) return;
  m.opening = true;
  rerender();
  try {
    let id;
    if (m.step === "review") {
      const f = m.form;
      id = await wiz("Open", { target: m.target, port: f.port, method: f.method, user: f.user, password: f.password, secretArn: f.secretArn, projectDir: f.projectDir, remember: !!f.remember, writes: !!f.writes });
    } else if (m.step === "direct-review") {
      id = await wiz("OpenDirect", { name: m.direct, password: m.form.password, projectDir: m.form.projectDir, remember: !!m.form.remember, writes: !!m.form.writes });
    } else {
      id = await wiz("OpenDocker", { name: m.docker.name, password: m.form.password, projectDir: m.form.projectDir, writes: !!m.form.writes });
    }
    closeModal();
    if (id) select(id);
  } catch (e) {
    if (state.modal !== m) return toast(errText(e), true);
    m.opening = false;
    const field = errField(e);
    if (field) m.fieldErr = { [field]: errText(e) };
    else m.error = errText(e);
    rerender();
  }
}

/* ---------- Start ---------- */

// Only macOS draws its window buttons over the header (a hidden title bar): elsewhere the system's
// title bar is above it.
if (!/Mac/.test(navigator.platform)) document.documentElement.classList.add("framed");

(async () => {
  try {
    const texts = await api("Texts");
    TEXT = texts;
    LANG = texts["desktop.lang"] || "en";
    document.documentElement.lang = LANG;
  } catch {
    /* the keys stay as the window's text */
  }
  renderTop();
  renderSide();
  renderDetail();
  Events.Emit("airlock:ready");
})();

/* ---------- Stop everything ---------- */

function stopAllHTML(m) {
  return `<div class="modal">
    <div class="m-head"><h2>${esc(t("ui.ssm_session_view.stop_every_session_and"))}</h2></div>
    <div class="m-body"><p>${esc(m.summary)}</p></div>
    <div class="m-foot"><span class="grow"></span><button class="btn" data-close autofocus>${esc(t("ui.ssm_session_view.cancel"))}</button>
      <button class="btn danger" data-confirm-stop-all>${esc(t("desktop.stop_all"))}</button></div>
  </div>`;
}

/* ---------- Settings ---------- */

// The Settings screen edits config.json as the TUI's does: sections on the left, their settings on
// the right; a setting opens its editor, checked as it is typed, saved or reset to its default.

async function openSettings() {
  openModal({ kind: "settings", loading: true, section: "" });
  await loadSettings();
}

async function loadSettings() {
  const m = state.modal;
  try {
    m.screen = await api("Settings");
    m.section ||= m.screen.sections?.[0]?.id ?? "";
    m.error = "";
  } catch (e) {
    m.error = errText(e);
  }
  m.loading = false;
  if (state.modal === m) rerender();
}

function settingRow(r, m) {
  const editing = m.edit === r.name;
  const flag = r.overriddenBy ? `<span class="badge writes">⚑ ${esc(r.overriddenBy)}</span>` : "";
  return `<div class="set ${editing ? "on" : ""}">
    <div class="row ${r.locked ? "disabled" : ""}" data-setting="open" data-v="${esc(r.name)}" tabindex="0">
      <div class="l1"><span class="name">${esc(r.label)}</span><span class="dim mono" style="font-weight:400">${esc(r.name)}</span></div>
      <div class="l2">${esc(r.description)}</div>
      <div class="side-acts"><span class="${r.value ? "" : "dim"}">${esc(r.summary)}</span><span class="badge ${r.sourceTone === "busy" ? "writes" : ""}">${esc(r.source)}</span>${flag}</div>
    </div>
    ${editing ? settingEditor(r, m) : ""}
  </div>`;
}

function settingEditor(r, m) {
  const v = m.value ?? "";
  let input;
  switch (r.kind) {
    case "toggle":
      input = `<div class="seg">${["true", "false"].map((x) => `<button type="button" class="${v === x ? "on" : ""}" data-setting="pick" data-v="${x}">${esc(x === "true" ? t("ui.settings.on") : t("ui.settings.off"))}</button>`).join("")}</div>`;
      break;
    case "choice":
      input = `<select class="inp" data-svalue>${r.options.map((o) => `<option value="${esc(o.Value)}" ${o.Value === v ? "selected" : ""}>${esc(o.Label || o.Value)}</option>`).join("")}</select>`;
      break;
    case "region":
      input = `<input class="inp" data-svalue value="${esc(v)}" list="set-regions" autocomplete="off" autofocus>
        <datalist id="set-regions">${(m.screen.regions ?? []).map((x) => `<option value="${esc(x.code)}">${esc(x.name)}</option>`).join("")}</datalist>`;
      break;
    default:
      input = `<input class="inp mono" data-svalue value="${esc(v)}" autocomplete="off" autofocus>`;
  }
  const chips = r.kind === "duration" && r.options?.length
    ? `<div class="inline" style="flex-wrap:wrap">${r.options.map((o) => `<button type="button" class="btn small" data-setting="pick" data-v="${esc(o.Value)}">${esc(o.Label || o.Value)}</button>`).join("")}</div>` : "";
  const help = r.kind === "choice" ? r.options.find((o) => o.Value === v)?.Help : "";
  const resettable = r.fromFile && !r.locked;
  return `<form class="set-edit" data-sform>
    ${input}${chips}
    ${help ? `<p class="hint">${esc(help)}</p>` : ""}
    ${m.invalid ? `<p class="ferr">${esc(m.invalid)}</p>` : ""}
    ${r.nextLaunch ? `<p class="hint">${esc(t("ui.settings.next_launch"))}</p>` : ""}
    <div class="inline"><button class="btn primary small" ${m.invalid ? "disabled" : ""}>${esc(t("desktop.w.save"))}</button>
      ${resettable ? `<button type="button" class="btn small" data-setting="reset" data-v="${esc(r.name)}">${esc(t("desktop.settings.reset"))}</button>` : ""}
      <button type="button" class="btn ghost small" data-setting="cancel">${esc(t("desktop.cancel"))}</button></div>
  </form>`;
}

function settingsHTML(m) {
  let body;
  if (m.loading) body = `<div class="loading"><span class="spin"></span>${esc(t("desktop.loading"))}</div>`;
  else if (!m.screen) body = `<p class="m-err">${esc(m.error)}</p>`;
  else {
    const sections = m.screen.sections ?? [];
    const section = sections.find((x) => x.id === m.section) ?? sections[0];
    const firstModule = sections.findIndex((x) => x.module);
    const nav = sections.map((x, i) => (i === firstModule ? `<p class="sec-group">${esc(t("ui.settings.section.modules"))}</p>` : "") + `<button class="sec ${x.id === section?.id ? "on" : ""} ${x.module ? "mod" : ""} ${x.off ? "off" : ""}" data-setting="section" data-v="${esc(x.id)}">${esc(x.title)}${x.off ? ` <span class="faint">${esc(t("ui.settings.module_off"))}</span>` : ""}</button>`).join("");
    body = `${m.error ? `<p class="m-err">${esc(m.error)}</p>` : ""}<div class="settings"><nav>${nav}</nav>
      <div class="set-rows">${(section?.rows ?? []).map((r) => settingRow(r, m)).join("")}</div></div>`;
  }
  const where = m.screen ? [t("desktop.settings.file", m.screen.path), m.screen.organization ? t("desktop.settings.org", m.screen.organization) : ""].filter(Boolean).join(" · ") : "";
  return `<div class="modal wide">
    <div class="m-head"><h2>${esc(t("desktop.settings"))}</h2>${where ? `<p class="mono" style="font-size:11px">${esc(where)}</p>` : ""}</div>
    <div class="m-body">${body}</div>
    <div class="m-foot"><span class="grow"></span><button class="btn" data-close>${esc(t("desktop.close"))}</button></div>
  </div>`;
}

const settingByName = (m, name) => (m.screen?.sections ?? []).flatMap((x) => x.rows).find((r) => r.name === name);

let validateTimer;
function settingInput(value) {
  const m = state.modal;
  m.value = value;
  clearTimeout(validateTimer);
  validateTimer = setTimeout(async () => {
    const invalid = await run(() => api("ValidateSetting", m.edit, value));
    if (state.modal !== m || m.value !== value) return;
    m.invalid = invalid ?? "";
    const box = $("layer").querySelector(".set-edit");
    const save = box?.querySelector("button.primary");
    if (save) save.disabled = !!m.invalid;
    box?.querySelector(".ferr")?.remove();
    if (m.invalid) save?.parentElement.insertAdjacentHTML("beforebegin", `<p class="ferr">${esc(m.invalid)}</p>`);
  }, 200);
}

async function settingSave() {
  const m = state.modal;
  if (!m.edit || m.invalid) return;
  const reload = await run(() => api("SetSetting", m.edit, m.value ?? ""));
  if (reload === undefined) return;
  settingDone(m, reload);
}

async function settingDone(m, reload) {
  if (reload) return location.reload();
  toast(t("desktop.settings.saved"));
  m.edit = "";
  await loadSettings();
}

async function settingsClick(el, d) {
  const m = state.modal;
  switch (d.setting) {
    case "section":
      m.section = d.v;
      m.edit = "";
      return rerender();
    case "open": {
      const r = settingByName(m, d.v);
      if (!r || r.locked) {
        if (r?.locked) toast(t("desktop.settings.locked"));
        return;
      }
      if (m.edit === r.name) return;
      Object.assign(m, { edit: r.name, value: r.value, invalid: "" });
      return rerender();
    }
    case "pick":
      m.value = d.v;
      m.invalid = "";
      settingInput(d.v);
      return rerender();
    case "cancel":
      m.edit = "";
      return rerender();
    case "reset": {
      const reload = await run(() => api("UnsetSetting", d.v));
      if (reload !== undefined) settingDone(m, reload);
    }
  }
}
