"use strict";
const main = document.querySelector("#main");
const menu = document.querySelector("#actions");
const language = document.querySelector("#language");
const dialog = document.querySelector("#dialog");
const notice = document.querySelector("#notice");
let bootstrap = null;
const repository = "https://github.com/sudogeeker/synology-wireguard-r1000";
const preferred = navigator.language.toLowerCase();
const guess = /^zh-(tw|hk|mo|hant)/.test(preferred) ? "zh-Hant" : preferred.startsWith("zh") ? "zh-Hans" : "en";
const savedLanguage = localStorage.getItem("synowg-language");
language.value = Array.from(language.options).some(o => o.value === savedLanguage) ? savedLanguage : guess;
document.documentElement.lang = language.value;

let selected = "";
let section = "peers";
let state = null;
let busy = false;
let backgroundRead = null;
let expired = false;
let timeout;
let transition;
let transitionUntil;

function t(key) {
  return messages[key]?.[language.selectedIndex] || key;
}
function el(tag, attrs, ...children) {
  const element = document.createElement(tag);
  Object.assign(element, attrs);
  element.append(...children.filter(child => child != null));
  return element;
}
const box = (className, ...items) => el("div", {className}, ...items);
const actions = (...items) => box("actions", ...items);
const row = (...items) => box("row", ...items);
const muted = content => el("span", {className:"muted"}, content);
const text = content => el("p", {}, content);
const title = content => el("h2", {}, content);
const stamp = unix => new Date(unix * 1000).toLocaleString(language.value);
const nasTime = () => state.now || Math.floor(Date.now()/1000);
const check = (label, input) => el("label", {className:"check"}, input, label);
const tag = (label, tone = "") => el("span", {className:"status " + tone}, label);
const shortKey = key => key.slice(0, 7) + "…" + key.slice(-6);

const symbols = {
  add:"M12 5v14M5 12h14",
  close:"M6 6l12 12M18 6L6 18",
  upload:"M12 15V3m-5 5 5-5 5 5M4 14v5q0 1 1 1h14q1 0 1-1v-5",
  download:"M12 3v12m-5-5 5 5 5-5M4 14v5q0 1 1 1h14q1 0 1-1v-5",
  log:"M5 3h14v18H5zM9 8h6M9 12h6M9 16h3",
  activity:"M2 12h5l3-9 4 18 3-9h5",
  settings:"M3 7h3m6 0h9M6 7a3 3 0 1 0 6 0 3 3 0 1 0-6 0M3 17h9m6 0h3m-9 0a3 3 0 1 0 6 0 3 3 0 1 0-6 0",
  edit:"M3 21l5-1L21 7l-4-4L4 16zM14 6l4 4",
  power:"M12 2v9M6 5a9 9 0 1 0 12 0",
  reload:"M20 10a8 8 0 1 0-.6 5M20 4v6h-6",
  clock:"M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0M12 7v5l3 2",
  rx:"M18 6 6 18M6 8v10h10",
  tx:"M6 18 18 6M8 6h10v10",
  key:"M11 15a5 5 0 1 1-2-2L19 3h3v4h-3v3h-3v2zM6 18h.1",
  copy:"M8 8h12v13H8zM15 5V3H4v13h1",
  peers:"M2 12a3 3 0 1 0 6 0 3 3 0 1 0-6 0M16 5a3 3 0 1 0 6 0 3 3 0 1 0-6 0M16 19a3 3 0 1 0 6 0 3 3 0 1 0-6 0M8 11l8-5M8 13l8 5",
  archive:"M3 4h18v5H3zM5 9v11h14V9M10 13h4",
  shield:"M12 2 3.8 5.3v5.2Q4 18 12 22q8-4 8.2-11.5V5.3zM8.7 12l2.4 2.4 4.7-5",
  chevron:"M9 6l6 6-6 6",
  trash:"M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15M10 10v7M14 10v7",
  server:"M3 4h18v6H3zM3 14h18v6H3zM7 7h.3M7 17h.3",
  link:"M9 15l6-6M7 11l-2 2a4.24 4.24 0 0 0 6 6l2-2M11 7l2-2a4.24 4.24 0 0 1 6 6l-2 2"
};
function icon(name) {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("aria-hidden", "true");
  const path = document.createElementNS(ns, "path");
  path.setAttribute("d", symbols[name]);
  svg.append(path);
  return svg;
}

function button(label, onclick, className = "", disabled = false, symbol) {
  return el("button", {type:"button", onclick, className, disabled},
    symbol ? icon(symbol) : null, el("span", {}, label));
}

function tool(label, symbol, onclick, disabled = false) {
  const control = el("button", {type:"button", className:"tool", onclick, disabled, title:label}, icon(symbol));
  control.setAttribute("aria-label", label);
  return control;
}

function show(message, success = false) {
  if (dialog.open) {
    const area = dialog.querySelector(".feedback");
    area.textContent = message;
    area.classList.toggle("error", !success);
    area.hidden = false;
    area.scrollIntoView({block:"nearest"});
    return;
  }
  notice.textContent = message;
  notice.hidden = false;
  clearTimeout(timeout);
  timeout = setTimeout(() => { notice.hidden = true; }, success ? 1800 : 7500);
}

function modal(label, ...children) {
  notice.hidden = true;
  dialog.replaceChildren(
    box("row heading", el("h2", {id:"dialog-title"}, label), tool(t("closed"), "close", () => dialog.close())),
    box("modal-body", ...children, el("div", {className:"notice feedback", hidden:true}))
  );
  if (!dialog.open) dialog.showModal();
  dialog.scrollTop = 0;
}
dialog.onclose = () => { if (!dialog.open) dialog.replaceChildren(); };
dialog.oncancel = event => { if (busy) event.preventDefault(); };

async function copy(content) {
  try {
    await navigator.clipboard.writeText(content);
    show(t("copied"), true);
  } catch {
    modal(t("copy"), el("pre", {}, content));
  }
}

function expire(message) {
  expired = true;
  bootstrap = null;
  notice.hidden = true;
  notice.replaceChildren();
  dialog.close();
  dialog.replaceChildren();
  state = null;
  menu.replaceChildren();
  main.replaceChildren(box("notice error", message));
  main.setAttribute("aria-busy", "false");
  throw new Error(message);
}

// Keep DSM's token in this closure. Only the two fixed same-origin CGI
// endpoints participate. A failed operation is never replayed.
const dsm = (() => {
  const options = {mode:"same-origin", credentials:"same-origin", cache:"no-store", redirect:"error"};
  const secondLogin = new Set(["backup", "restore", "upgrade", "helper-rollback", "revoke", "remove"]);
  let token = "";

  async function getToken() {
    try {
      const response = await fetch("/webman/login.cgi?enable_syno_token=yes", {
        ...options, referrerPolicy:"no-referrer", signal:AbortSignal.timeout(10000)
      });
      if (response.ok) {
        const login = await response.json();
        const value = login?.SynoToken ?? login?.data?.SynoToken;
        if (login?.success !== false && typeof value === "string" && /^[A-Za-z0-9._~+/=-]{1,512}$/.test(value)) {
          return value;
        }
      }
    } catch {
      // Do not expose DSM responses or exceptions to the UI.
    }
    token = "";
    expire(t("signInFailed"));
  }

  function headers() {
    const result = {"X-SynoWG":"1"};
    if (token) result["X-SYNO-TOKEN"] = token;
    return result;
  }

  async function open() {
    const {version, digest} = document.body.dataset;
    const template = document.querySelector("#bootstrap");
    const command = template.content.textContent;
    template.remove();
    if (version && digest && command) return {version, digest, command};

    token = await getToken();
    const response = await fetch("index.cgi?bootstrap=1", {
      ...options, headers:headers(), referrerPolicy:"no-referrer", signal:AbortSignal.timeout(15000)
    });
    if (!response.ok || !response.headers.get("content-type")?.startsWith("application/json")) {
      expire(t("session"));
    }
    const data = await response.json();
    if (!data.version || !/^[0-9a-f]{64}$/.test(data.digest) || typeof data.command !== "string" || !data.command) {
      expire(t("session"));
    }
    return data;
  }

  async function post(action, values) {
    // A second DSM login can rotate both the session cookie and the token.
    if (token && secondLogin.has(action)) token = await getToken();
    if (expired) throw new Error(t("session"));
    const upload = action === "upgrade";
    return fetch("index.cgi", {
      ...options, method:"POST", referrerPolicy:"origin",
      headers:{...headers(), "Content-Type":upload ? "application/octet-stream" : "application/json"},
      body:upload ? values : JSON.stringify({action, ...values})
    });
  }
  return {open, post, clear:() => { token = ""; }};
})();

async function request(action, values = {}) {
  const res = await dsm.post(action, values);
  if (res.status === 403 || res.status === 401) {
    dsm.clear();
    expire(t("session"));
  }
  if (!res.ok) throw new Error(t("error"));
  const reply = await res.json();
  // A concurrent poll may have already cleared the page on session expiry.
  if (expired) throw new Error(t("session"));
  if (reply.code === "LOGIN_AGAIN") throw new Error(t("again"));
  if (reply.code === "PROFILE_CHANGED") throw new Error(t("changed"));
  if (action === "doctor" && reply.installed) return reply;
  if (!reply.ok) throw new Error(reply.error || t("error"));
  return reply;
}

// A traffic sample must not replace the controls under a pointer or keyboard focus.
const readings = new Set(["now", "handshake", "rx", "tx"]);
const layoutState = data => JSON.stringify(data, (key, value) => readings.has(key) ? undefined : value);

function refresh() {
  if (!bootstrap || expired || busy || backgroundRead || document.hidden) return;
  backgroundRead = loadState(false).finally(() => { backgroundRead = null; });
}

async function loadState(afterAction) {
  try {
    const next = await request("status");
    if (expired || (busy && !afterAction)) return;
    if (!afterAction && !transition && state && layoutState(state) === layoutState(next)) {
      state = next;
      updateCounters();
      return;
    }
    state = next;
    if (transition) {
      if ((transition === "revoke" && next.code === "INITIALIZE") || transition === next.version && next.installed) {
        show(transition === "revoke" ? t("removed") : t("updated") + " " + next.version);
        transition = null;
      } else if (next.failedRelease === transition) {
        transition = null;
      } else if (performance.now() >= transitionUntil) {
        transition = null;
        show(t("transitionFailed"));
      }
    }
    render();
  } catch (err) {
    if (!expired && (!busy || afterAction)) {
      dialog.close();
      state = null;
      menu.replaceChildren();
      main.replaceChildren(box("notice error", t("offline"), button(t("check"), refresh)));
    }
  } finally {
    main.setAttribute("aria-busy", "false");
  }
}

function setBusy(value) {
  busy = value;
  document.body.setAttribute("aria-busy", String(value));
  for (const section of [main, menu, dialog, language]) section.inert = value;
}

async function run(action, values = {}, success) {
  if (busy || expired) return;
  setBusy(true);
  notice.hidden = true;
  let completed = false;
  try {
    if (values.name && action !== "upgrade" && !values.revision) {
      const current = state?.interfaces?.find(item => item.name === values.name);
      if (current?.revision) values = {...values, revision:current.revision};
    }
    const result = await request(action, values);
    if (success) success(result);
    else {
      dialog.close();
      if (["upgrade", "helper-rollback", "revoke"].includes(action)) {
        transition = action === "revoke" ? action : result.id;
        transitionUntil = performance.now()+60000;
        show(t("accepted"));
      }
    }
    completed = true;
  } catch (err) {
    if (!expired) show(err.message);
  } finally {
    // Drain a poll issued before the action, then render the committed revision
    // before allowing another edit or a rollback.
    if (backgroundRead) await backgroundRead;
    if (!expired) await loadState(true);
    setBusy(false);
  }
  return completed;
}


function setup() {
  const {version, digest, command} = bootstrap;
  const cmd = command.trim();
  const link = (path, label) => el("a", {href:repository + path, target:"_blank", rel:"noopener noreferrer"}, label);
  main.replaceChildren(box("panel stack setup",
    row(el("h1", {}, t("initializing")), muted(version)),
    state.lastError ? issue(state.lastError) : muted("DS723+ · r1000 · DSM " + state.system),
    state.code === "HELPER_OFFLINE" ? box("notice", t("offline")) : null,
    el("section", {}, row(title(t("verify")), link("/releases", "GitHub Releases")),
      text(t("verifyHelp")), el("pre", {}, "SHA-256  " + digest),
      link("/blob/main/docs/INSTALL.md", t("verifySteps"))),
    el("section", {}, row(title(t("setupCommand")), button(t("copy"), () => copy(cmd), "primary", !!state.lastError, "copy")),
      el("pre", {}, cmd)),
    el("section", {}, title(t("scope")), text(t("scopeHelp")),
      el("pre", {}, "/usr/local/bin/synowg\n/usr/local/libexec/synowg\n/usr/local/etc/synowg\n/etc/systemd/system/synowg-helper.service\n/run/synowg/local.sock"),
      text(t("revokeHelp"))),
    actions(button(t("check"), refresh, "", false, "reload"))
  ));
}

function field(label, options, full = false, hint = "") {
  const input = el("input", {autocomplete:"off", spellcheck:false, ...options});
  return el("label", {className:full ? "field fill" : "field"},
    box("field-label", label, hint ? muted(hint) : null), input);
}

function form(submit, handler, ...content) {
  const f = el("form", {autocomplete:"off"}, ...content,
    box("actions form-actions", button(t("cancel"), () => dialog.close()),
      el("button", {className:"primary", type:"submit"}, submit)));
  f.onsubmit = async event => {
    event.preventDefault();
    try { await handler(f); } catch (err) { show(err.message); }
  };
  return f;
}

function targetField(value = "", required = false) {
  return field(t("target"), {name:"target", value, required, maxLength:64, placeholder:t("targetHint")}, true);
}

function peerFields(p, remove) {
  const endpoint = field("Endpoint", {name:"endpoint", value:p.endpoint || "", placeholder:"vpn.example.com:51820"}, false, t("optional"));
  const keepalive = field("Keepalive", {name:"keepalive", type:"number", min:0, max:65535,
    value:p.keepalive ?? "", placeholder:"0"}, false, t("seconds"));
  const timer = keepalive.querySelector("input");
  let edited = p.keepalive != null;
  timer.oninput = () => { edited = true; };
  endpoint.querySelector("input").oninput = event => {
    if (!edited) timer.value = event.target.value.trim() ? 25 : "";
  };
  const summary = el("summary", {}, icon("peers"), el("span", {}, p.endpoint || (p.publicKey ? shortKey(p.publicKey) : t("peer"))), icon("chevron"));
  const group = el("details", {className:"peer-edit", open:true}, summary,
    box("fields",
      field(t("pk"), {name:"public", value:p.publicKey || "", required:true, maxLength:44}, true),
      field("AllowedIPs", {name:"allowed", value:(p.allowedIPs || []).join(", "), required:true, placeholder:"10.77.0.1/32, 10.77.0.3/32"}, true),
      endpoint, keepalive,
      field(t("psk"), {name:"psk", type:"password", autocomplete:"new-password", maxLength:44,
        placeholder:p.publicKey ? t("keep") : ""}, true, t("optional"))),
    actions(button(t("delPeer"), () => remove(group), "plain danger", false, "trash"))
  );
  return group;
}

function routeFields(c) {
  const gateway = c.gateway;
  const gatewayOn = el("input", {name:"gateway", type:"checkbox", checked:!!gateway});
  const autoRoutes = el("input", {name:"routes", type:"checkbox", checked:!c.noRoutes, disabled:!!gateway});
  const routing = el("fieldset", {className:"stack", hidden:!gateway, disabled:!gateway},
    box("fields",
      field(t("lan"), {name:"lan", value:gateway?.lan || "", required:true, placeholder:"eth0"}),
      field(t("source"), {name:"source", value:gateway?.source || "", required:true, placeholder:"10.77.0.3/32"}),
      field(t("destination"), {name:"network", value:gateway?.network || "", required:true, placeholder:"192.168.50.0/24"}, true)),
    check(t("forward"), el("input", {name:"forward", type:"checkbox", checked:!!gateway?.forward})),
    check("NAT · MASQUERADE", el("input", {name:"nat", type:"checkbox", checked:!!gateway?.nat}))
  );
  gatewayOn.onchange = () => {
    routing.hidden = routing.disabled = !gatewayOn.checked;
    autoRoutes.disabled = gatewayOn.checked;
    if (gatewayOn.checked) autoRoutes.checked = true;
  };
  return el("details", {className:"routing", open:!!gateway || !!c.noRoutes},
    el("summary", {}, t("routing"), icon("chevron")),
    box("stack", check(t("autoRoutes"), autoRoutes), check(t("gateway"), gatewayOn), routing,
      c.dns?.length ? muted("DNS · " + c.dns.join(", ") + " · " + t("dns")) : null));
}

function selectProfile(name, tab = "peers") {
  selected = name;
  section = tab;
  dialog.close();
}

function editProfile(item, addPeer = false) {
  const c = item?.config || {};
  const peers = box("peer-list");
  const target = targetField(c.target);
  const add = button(t("addPeer"), () => appendPeer({}, true), "plain", false, "add");
  const editor = box("editor",
    box("stack config",
      box("fields",
        field(t("name"), {name:"name", value:item?.name || "", placeholder:"wg0", readOnly:!!item, required:true, maxLength:15}),
        field(t("address"), {name:"addresses", value:(c.addresses || []).join(", "), placeholder:"10.77.0.2/32", required:true}),
        field(t("port"), {name:"port", value:c.listenPort || "", type:"number", min:0, max:65535, placeholder:t("automatic")}, false, t("optional")),
        field("MTU", {name:"mtu", value:c.mtu || 1420, type:"number", min:576, max:9000, required:true}), target),
      routeFields(c)),
    box("stack peer-fields", peers, actions(add))
  );
  function updateLayout() {
    const hasPeers = !!peers.childElementCount;
    editor.classList.toggle("with-peers", hasPeers);
    target.hidden = !hasPeers;
    target.querySelector("input").disabled = !hasPeers;
  }
  function appendPeer(peer, focus) {
    const group = peerFields(peer, entry => {
      entry.remove();
      if (peers.childElementCount === 1) peers.firstElementChild.open = true;
      updateLayout();
    });
    if (focus) {
      for (const existing of peers.children) existing.open = false;
    }
    group.open = focus || !peers.childElementCount;
    peers.append(group);
    updateLayout();
    if (focus && dialog.open) group.querySelector("input").focus();
  }
  for (const peer of c.peers || []) appendPeer(peer, false);
  if (addPeer) appendPeer({}, true);
  updateLayout();
  const submit = f => {
    const data = new FormData(f);
    const name = data.get("name").trim();
    const lines = ["[Interface]", "Address = " + data.get("addresses").trim(), "MTU = " + data.get("mtu")];
    if (Number(data.get("port"))) lines.push("ListenPort = " + data.get("port"));
    if (c.dns?.length) lines.push("DNS = " + c.dns.join(", "));
    if (!data.has("routes") && !data.has("gateway")) lines.push("Table = off");
    for (const group of peers.children) {
      const value = key => group.querySelector('[name="' + key + '"]').value.trim();
      lines.push("[Peer]", "PublicKey = " + value("public"), "AllowedIPs = " + value("allowed"));
      if (value("endpoint")) lines.push("Endpoint = " + value("endpoint"));
      if (value("keepalive")) lines.push("PersistentKeepalive = " + value("keepalive"));
      if (value("psk")) lines.push("PresharedKey = " + value("psk"));
    }
    const dataToSave = {name, revision:item?.revision, config:lines.join("\n"), target:data.get("target")?.trim() || ""};
    if (data.has("gateway")) dataToSave.gateway = {
      lan:data.get("lan"), source:data.get("source"), network:data.get("network"),
      forward:data.has("forward"), nat:data.has("nat")
    };
    return run(item ? "edit" : "new", dataToSave, () => selectProfile(name, peers.childElementCount ? "peers" : "key"));
  };
  const f = form(t("save"), submit, editor);
  f.addEventListener("invalid", event => {
    const group = event.target.closest("details");
    if (group) group.open = true;
  }, true);
  modal(item ? t("edit") + " · " + item.name : t("add"), f);
  const first = addPeer ? peers.lastElementChild.querySelector("input") : f.elements[item ? "addresses" : "name"];
  first.focus();
}

function importProfile() {
  const revisions = new Map((state.interfaces || []).map(s => [s.name, s.revision]));
  const fileField = field(t("file"), {type:"file", name:"file", accept:".conf", required:true});
  const nameField = field(t("name"), {name:"name", placeholder:"wg0", maxLength:15, required:true});
  const nameInput = nameField.querySelector("input");
  fileField.querySelector("input").onchange = event => {
    const base = event.target.files[0]?.name.replace(/\.conf$/i, "");
    if (!nameInput.value && base && /^[A-Za-z0-9_.-]{1,15}$/.test(base)) nameInput.value = base;
  };
  const submit = async f => {
    const data = new FormData(f);
    const file = data.get("file");
    if (file.size > 65536) throw new Error(t("size"));
    const name = data.get("name").trim();
    const target = data.get("target").trim();
    const config = await file.text();
    const revision = revisions.has(name) ? revisions.get(name) : "absent";
    await run("import", {name, config, target, revision}, () => selectProfile(name));
  };
  modal(t("import"), form(t("save"), submit, fileField, nameField, targetField()));
}

function confirmOperation(label, help, word, action, data = {}) {
  const submit = f => {
    const input = new FormData(f).get("word");
    if (input === word) return run(action, {...data, confirm:word});
  };
  modal(label, form(label, submit, text(help), field(t("type") + " " + word, {name:"word", required:true, pattern:word})));
}

function settings() {
  const upload = async f => {
    const file = new FormData(f).get("update");
    if (file.size > 16*1024*1024) throw new Error(t("size"));
    await run("upgrade", file);
  };
  modal(t("manage") + " · " + state.version,
    form(t("upgrade"), upload, field(t("updateFile"), {type:"file", name:"update", accept:".swu", required:true})),
    state.previousRelease ? actions(button(t("previous") + " · " + state.previousRelease,
      () => run("helper-rollback"), "", false, "reload")) : null,
    box("actions separated",
      button(t("revoke"), () => confirmOperation(t("revoke"), t("revokeHelp"), "REVOKE", "revoke")),
      button(t("purge"), () => confirmOperation(t("purge"), t("purgeHelp"), "PURGE", "revoke"), "danger"))
  );
}

function issue(message) {
  const tips = [
    [/route conflict|overlap|route through|DNS server/i, "routeHelp"],
    [/another owner|name is in use|ownership/i, "ownerHelp"],
    [/service is unreachable/i, "serviceHelp"],
    [/handshake|endpoint|test address/i, "peerHelp"],
    [/kernel|module|r1000|DSM release/i, "repair"]
  ];
  const hint = tips.find(([pattern]) => pattern.test(message));
  return box("notice error", message, hint ? text(t(hint[1])) : null);
}

function diagnostics(reply) {
  modal(t("diagnostic"),
    reply.ok ? tag(t("diagnosed"), "ok") : issue(reply.error),
    text("DSM " + (reply.system || state.system) + " · SynoWG " + state.version),
    reply.text ? el("pre", {}, reply.text) : null
  );
}

function routes(s, action) {
  const {name, revision} = s;
  if (!s.config.target) {
    const target = targetField("", true);
    const input = target.querySelector("input");
    const hosts = s.config.peers.flatMap(p => p.allowedIPs)
      .filter(ip => ip.endsWith("/32") || ip.endsWith("/128")).map(ip => ip.split("/")[0]);
    const choose = host => button(host, () => { input.value = host; input.focus(); }, "compact");
    const save = async () => {
      if (!await run("target", {name, revision, target:input.value.trim()})) return;
      const saved = state?.interfaces?.find(item => item.name === name);
      if (saved?.config?.target) routes(saved, action);
    };
    modal(t("target") + " · " + name, form(t("preview"), save, target, muted(t("targetHelp")), actions(...hosts.map(choose))));
    return;
  }
  run("preview", {name, revision}, reply => {
    modal(t("preview") + " · " + name, el("pre", {}, reply.routes.join("\n")),
      actions(button(t("cancel"), () => dialog.close()),
        button(action === "restart" ? t("restart") : t("connect"),
          () => run(action, {name, revision, token:reply.token}), "primary", false, "power")));
  });
}

function download(name) {
  run("export", {name}, reply => {
    const link = el("a", {download:name + ".redacted.conf", href:URL.createObjectURL(new Blob([reply.text], {type:"text/plain"}))});
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 1000);
  });
}

function bytes(n) {
  let unit = 0;
  while (n >= 1024 && unit < 5) { n /= 1024; unit++; }
  return n.toLocaleString(language.value, {maximumFractionDigits:1}) + " " + ["B", "KiB", "MiB", "GiB", "TiB", "PiB"][unit];
}

function handshake(peer) {
  if (!peer?.handshake) return t("never");
  if (peer.state !== "recent") return t("stale");
  return Math.max(0, nasTime() - peer.handshake) + " " + t("ago");
}

function metrics() {
  const metric = (key, label, symbol) => box("metric " + key,
    box("metric-label", icon(symbol), label), el("strong", {id:key}));
  return box("metrics weave",
    metric("last", t("handshake"), "clock"),
    metric("received", t("rx"), "rx"),
    metric("sent", t("tx"), "tx")
  );
}

function updateCounters() {
  const s = state.interfaces?.find(item => item.name === selected);
  const last = main.querySelector("#last");
  if (!last || !s?.config) return;
  const peers = s.peers || [];
  const latest = peers.reduce((found, p) => p.handshake > (found?.handshake || 0) ? p : found, null);
  const sum = key => bytes(peers.reduce((total, p) => total + p[key], 0));
  const counters = s.up && peers.length;
  last.textContent = s.up ? handshake(latest) : "—";
  last.title = latest ? stamp(latest.handshake) : "";
  const display = (id, key) => {
    const node = main.querySelector(id);
    if (!counters) {
      node.textContent = "—";
      return;
    }
    const [value, unit] = sum(key).split(" ");
    node.replaceChildren(value, el("small", {}, unit));
  };
  display("#received", "rx");
  display("#sent", "tx");
  const left = main.querySelector("#remaining");
  if (left) left.textContent = Math.max(0, s.pending - nasTime()) + " s";
  for (const entry of main.querySelectorAll(".peer-row")) {
    const peer = peers.find(p => p.publicKey === entry.dataset.key);
    const age = entry.querySelector(".peer-age");
    age.textContent = s.up ? handshake(peer) : "—";
    age.title = peer?.handshake ? stamp(peer.handshake) : "";
    entry.querySelector(".peer-rx").textContent = peer ? bytes(peer.rx) : "—";
    entry.querySelector(".peer-tx").textContent = peer ? bytes(peer.tx) : "—";
  }
}

function peerDetails(s, peer) {
  const {name, revision} = s;
  const current = state.interfaces.find(item => item.name === name);
  const sample = current?.peers?.find(entry => entry.publicKey === peer.publicKey);
  const edit = () => {
    editProfile(s);
    for (const group of dialog.querySelectorAll(".peer-edit")) {
      const input = group.querySelector('[name="public"]');
      group.open = input.value === peer.publicKey;
      if (group.open) input.focus();
    }
  };
  const clear = () => run("peer-clear-psk", {name, revision, peer:peer.publicKey});
  modal(peer.endpoint || t("peer"),
    row(title(t("pk")), button(t("copy"), () => copy(peer.publicKey), "plain", false, "copy")),
    el("pre", {}, peer.publicKey),
    box("stack", muted("AllowedIPs"), el("code", {}, peer.allowedIPs.join(", "))),
    row(muted("Endpoint"), peer.endpoint || t("dynamic")),
    row(muted("PersistentKeepalive"), peer.keepalive + " s"),
    s.up ? row(muted(t("handshake")), sample?.handshake ? stamp(sample.handshake) : t("never")) : null,
    actions(button(t("edit"), edit, "primary", !!s.pending || !!s.live, "edit"),
      button(t("clearPSK"), clear, "plain danger", !!s.pending || !!s.live))
  );
}

function peerPanel(s) {
  const peers = (s.live || s.config).peers || [];
  if (!peers.length) return box("no-peers", icon("peers"), muted(t("noPeer")));
  const head = box("peer-grid peer-head", muted("Endpoint"), muted("AllowedIPs"),
    muted(t("handshake")), muted("RX"), muted("TX"));
  const table = box("peer-table", head);
  for (const p of peers) {
    const stat = s.peers?.find(peer => peer.publicKey === p.publicKey);
    const endpoint = p.endpoint || t("dynamic");
    const age = el("span", {className:"peer-age " + (stat?.state || "")});
    const item = el("button", {type:"button", className:"peer-grid peer-row", onclick:() => peerDetails(s, p)},
      box("identity", el("strong", {}, endpoint), el("code", {}, shortKey(p.publicKey))),
      box("allowed", ...p.allowedIPs.map(ip => el("code", {}, ip))),
      age, box("traffic", icon("rx"), el("span", {className:"peer-rx"})),
      box("traffic", icon("tx"), el("span", {className:"peer-tx"})), icon("chevron"));
    item.dataset.key = p.publicKey;
    table.append(item);
  }
  return table;
}

function keyPanel(s) {
  const entry = (label, content) => box("stack key-line",
    row(title(label), button(t("copy"), () => copy(content), "plain", false, "copy")),
    el("pre", {}, content));
  return box("pane stack", entry(s.live ? t("draftKey") : t("key"), s.publicKey), entry(t("segment"), s.server));
}

function backupTime(id) {
  const iso = id.replace(/^(\d{4})(\d\d)(\d\d)T(\d\d)(\d\d)(\d\d)\.(\d{3})\d+Z$/, "$1-$2-$3T$4:$5:$6.$7Z");
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? id : date.toLocaleString(language.value);
}

function backups(s) {
  const {name, revision} = s;
  const remove = () => confirmOperation(t("remove") + " · " + name, t("removeHelp"), "PURGE", "remove", {name, revision});
  return box("pane stack",
    actions(button(t("backup"), () => run("backup", {name, revision}), "", false, "archive"),
      button(t("export"), () => download(name), "", false, "download"),
      button(t("rollback"), () => run("rollback", {name, revision}), "", !s.canRollback || !!s.pending, "reload")),
    ...(s.backups || []).slice().reverse().map(id => box("row backup",
      el("time", {title:id}, backupTime(id)), button(t("restore"), () => run("restore", {name, revision, id}), "plain", !!s.pending))),
    box("actions separated", button(t("remove"), remove, "plain danger", s.enabled || !!s.pending, "trash"),
      s.enabled ? muted(t("disableFirst")) : null)
  );
}

function detailPanel(s) {
  const tab = (label, name, symbol) => {
    const control = button(label, () => { section = name; render(); }, "tab", false, symbol);
    control.setAttribute("aria-pressed", String(section === name));
    return control;
  };
  const contents = {peers:peerPanel, key:keyPanel, backups};
  const add = button(t("addPeer"), () => editProfile(s, true), "plain compact", !!s.pending, "add");
  return box("panel details",
    box("tabbar",
      box("tabs", tab(t("peers"), "peers", "peers"), tab(t("keys"), "key", "key"), tab(t("backups"), "backups", "archive")),
      section === "backups" ? null : add),
    contents[section](s)
  );
}

function controls(s) {
  const {name, revision} = s;
  const pending = !!s.pending;
  const commands = actions(button(t("edit"), () => editProfile(s), "", pending, "edit"));
  if (!s.up || (s.draft && !pending)) {
    commands.append(button(s.up ? t("apply") : t("connect"), () => routes(s, "up"),
      "primary", !state.active || !s.config.peers?.length, "power"));
  }
  if (s.up) {
    if (!pending && !s.draft) commands.append(button(t("restart"), () => routes(s, "restart"), "", false, "reload"));
    commands.append(button(t("disconnect"), () => run("down", {name, revision}), "disconnect", false, "power"));
  } else if (s.retry) commands.append(button(t("cancel"), () => run("down", {name, revision})));
  return commands;
}

function servicePanel(s) {
  const {name, revision} = s;
  const live = s.live || s.config;
  const result = s.service.result || "unknown";
  const boot = el("input", {type:"checkbox", className:"switch", checked:s.enabled,
    disabled:!s.enabled && (!s.verified || s.draft || !!s.pending)});
  boot.onchange = () => run(boot.checked ? "enable" : "disable", {name, revision});
  const startup = el("label", {className:"startup", title:boot.disabled ? t("bootHelp") : ""}, t("boot"), boot);
  const tone = result === "reachable" ? "ok" : ["unreachable", "stale", "never"].includes(result) ? "warn" : "";
  const resultTag = tag(t(result), tone);
  if (s.service.at) resultTag.title = stamp(s.service.at);
  const service = box("service",
    box("service-host", icon("server"), live.target || t("target")), resultTag,
    button(t("test"), () => run("test", {name, revision}), s.pending && result !== "reachable" ? "primary compact" : "compact",
      !s.up, "activity"));
  return box("servicebar", service, startup);
}

function profilePanel(s) {
  const {name, revision} = s;
  if (!s.config) return box("panel pane stack", title(name), issue(s.error || t("error")), text(t("repair")));
  const live = s.live || s.config;
  const activePort = s.up ? s.listenPort : live.listenPort;
  const port = activePort || (s.up ? "—" : t("automatic"));
  const info = box("meta",
    el("span", {}, live.gateway ? "Gateway" : t("endpointMode")),
    s.type ? el("span", {}, s.type === "wireguard" ? "WireGuard" : s.type) : null,
    el("span", {id:"udp-port"}, "UDP " + port),
    el("span", {}, "MTU " + live.mtu));
  const panel = box("profile stack",
    box("overview", box("title-line", el("h1", {}, name), tag(s.up ? t("up") : t("down"), s.up ? "ok" : "")),
      controls(s), info));
  if (s.error) {
    const alert = issue(s.error);
    if (s.retry) alert.append(text(t("retry") + " " + stamp(s.retry)));
    panel.append(alert);
  }
  if (s.pending) {
    panel.append(box("notice row",
      box("countdown", icon("clock"), t("pending"), el("b", {id:"remaining"})),
      actions(button(t("cancel"), () => run("cancel", {name, revision}), "compact"),
        button(t("confirm"), () => run("confirm", {name, revision}), "primary compact", s.service.result !== "reachable"))));
  } else if (s.draft) panel.append(box("notice row", t("draft"),
    section === "backups" ? null : button(t("rollback"), () => run("rollback", {name, revision}), "compact")));
  panel.append(box("panel summary", metrics(), servicePanel(s)), detailPanel(s));
  return panel;
}

function sidebar(items, add, importer) {
  const list = box("tunnel-list");
  for (const item of items) {
    const profile = item.live || item.config;
    const choose = () => {
      selectProfile(item.name, item.config?.peers?.length ? "peers" : "key");
      render();
    };
    const control = el("button", {type:"button", className:"tunnel", onclick:choose},
      box("tunnel-icon", icon("link")),
      box("tunnel-id", el("strong", {}, item.name), muted(profile?.addresses?.join(", ") || "—")),
      el("span", {className:"dot " + (item.up ? "ok" : ""), title:item.up ? t("up") : t("down")}));
    control.setAttribute("aria-pressed", String(item.name === selected));
    list.append(control);
  }
  return el("aside", {className:"sidebar panel"},
    box("sidebar-title", title(t("tunnels")), muted(String(items.length))), list, box("create", add, importer));
}

function render() {
  menu.replaceChildren();
  if (transition) {
    main.replaceChildren(box("panel pane stack", text(t("accepted")), actions(button(t("check"), refresh))));
    return;
  }
  if (!state.installed) return setup();
  const module = button(state.moduleReady ? t("ready") : t("unchecked"),
    () => run("preflight", {}, () => show(t("preflightOK"), true)), "module plain", !state.active, "shield");
  module.title = t("preflight");
  module.classList.toggle("ok", state.moduleReady);
  menu.append(module,
    button(t("diagnostic"), () => run("doctor", {}, diagnostics), "plain", false, "activity"),
    button(t("logs"), () => run("logs", {}, r => modal(t("logs"), el("pre", {}, r.text || t("logEmpty")))), "plain", false, "log"),
    button(t("manage"), settings, "plain", false, "settings"));
  const items = state.interfaces || [];
  const current = items.find(s => s.name === selected) || items[0];
  if (current?.name !== selected) section = current?.config?.peers?.length ? "peers" : "key";
  selected = current?.name || "";
  main.replaceChildren();
  if (!state.active) main.append(box("notice", t("stopped")));
  if (state.failedRelease) main.append(box("notice error", t("upgradeFailed") + " " + state.failedRelease));
  if (state.lastError) main.append(issue(state.lastError));
  const add = button(t("add"), () => editProfile(null), "primary", !state.active, "add");
  const importer = button(t("import"), importProfile, "importer", !state.active, "upload");
  if (!current) {
    main.append(box("panel empty weave", icon("link"), el("h1", {}, t("empty")), actions(add, importer)));
    return;
  }
  main.append(box("layout", sidebar(items, add, importer), profilePanel(current)));
  updateCounters();
  const selectedTunnel = main.querySelector(".tunnel[aria-pressed=true]");
  if (selectedTunnel?.parentElement.scrollWidth > selectedTunnel?.parentElement.clientWidth) {
    selectedTunnel.parentElement.scrollLeft = selectedTunnel.offsetLeft - selectedTunnel.parentElement.offsetLeft;
  }
}

language.onchange = () => {
  notice.hidden = true;
  notice.replaceChildren();
  localStorage.setItem("synowg-language", language.value);
  document.documentElement.lang = language.value;
  if (state) render(); else refresh();
};

async function start() {
  try {
    bootstrap = await dsm.open();
  } catch {
    dsm.clear();
    if (!expired) {
      main.replaceChildren(box("notice error", t("session")));
      main.setAttribute("aria-busy", "false");
    }
    return;
  }
  document.addEventListener("visibilitychange", () => { if (!document.hidden) refresh(); });
  setInterval(refresh, 5000);
  refresh();
}
start();
