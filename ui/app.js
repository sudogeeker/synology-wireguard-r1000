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
language.value = localStorage.getItem("synowg-language") || guess;
document.documentElement.lang = language.value;

let selected = "";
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
const box = (cls, ...items) => el("div", {className: cls}, ...items);
const actions = (...items) => box("actions", ...items);
const row = (...items) => box("row", ...items);
const muted = text => el("span", {className: "muted"}, text);
const text = content => el("p", {}, content);
const title = content => el("h2", {}, content);
const button = (label, onclick, className = "", disabled = false) =>
  el("button", {type: "button", onclick, className, disabled}, label);
const tag = (label, cls = "") => el("span", {className: "pill " + cls}, label);
const stamp = unix => new Date(unix * 1000).toLocaleString(language.value);
const nasTime = () => state.now || Math.floor(Date.now()/1000);
const check = (label, input) => el("label", {className: "check"}, input, label);

function show(message) {
  if (dialog.open) {
    const area = dialog.querySelector(".feedback");
    area.textContent = message;
    area.hidden = false;
    area.scrollIntoView({block: "nearest"});
    return;
  }
  notice.textContent = message;
  notice.hidden = false;
  clearTimeout(timeout);
  timeout = setTimeout(() => { notice.hidden = true; }, 7500);
}

function modal(label, ...children) {
  notice.hidden = true;
  dialog.replaceChildren(
    box("row heading", title(label), button(t("closed"), () => dialog.close(), "plain")),
    box("stack", ...children, box("notice error feedback"))
  );
  dialog.querySelector(".feedback").hidden = true;
  if (!dialog.open) dialog.showModal();
  dialog.scrollTop = 0;
}
dialog.onclose = () => { if (!dialog.open) dialog.replaceChildren(); };

async function copy(content) {
  try {
    await navigator.clipboard.writeText(content);
    show(t("copied"));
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

function refresh() {
  if (!bootstrap || expired || busy || backgroundRead || document.hidden) return;
  backgroundRead = loadState(false).finally(() => { backgroundRead = null; });
}

async function loadState(afterAction) {
  try {
    const next = await request("status");
    if (expired || (busy && !afterAction)) return;
    if (state && !state.installed && !next.installed && !transition &&
        state.code === next.code && state.system === next.system && state.lastError === next.lastError) return;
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
      } else show(t("done"));
    }
  } catch (err) {
    if (!expired) show(err.message);
  } finally {
    // Drain a poll issued before the action, then render the committed revision
    // before allowing another edit or a rollback.
    if (backgroundRead) await backgroundRead;
    if (!expired) await loadState(true);
    setBusy(false);
  }
}

function setup() {
  const {version, digest, command} = bootstrap;
  const cmd = command.trim();
  main.replaceChildren(box("panel stack setup",
    row(el("h1", {}, t("initializing")), tag(version)),
    state.lastError ? issue(state.lastError) : muted("DS723+ · r1000 · DSM " + state.system),
    state.code === "HELPER_OFFLINE" ? box("notice", t("offline")) : null,
    text(t("setupLead")),
    el("section", {}, title(t("verify")), text(t("verifyHelp")),
      el("a", {href: repository + "/releases", target: "_blank", rel: "noopener noreferrer"}, repository + "/releases"),
      el("pre", {}, "SHA-256  " + digest),
      el("a", {href: repository + "/blob/main/docs/INSTALL.md", target: "_blank", rel: "noopener noreferrer"}, t("verifySteps"))),
    el("section", {}, title(t("setupCommand")), el("pre", {}, cmd), text(t("setupEnd")),
      actions(button(t("copy"), () => copy(cmd), "primary", !!state.lastError), button(t("check"), refresh))),
    el("section", {}, title(t("scope")), text(t("scopeHelp")),
      el("pre", {}, "/usr/local/bin/synowg\n/usr/local/libexec/synowg\n/usr/local/etc/synowg\n/etc/systemd/system/synowg-helper.service\n/run/synowg/local.sock"),
      text(t("revokeHelp")))
  ));
}

function field(label, options, full = false) {
  const input = el("input", {autocomplete: "off", spellcheck: false, ...options});
  return el("label", {className: full ? "fill" : ""}, label, input);
}

function form(submit, handler, ...content) {
  const f = el("form", {autocomplete:"off"}, ...content,
    actions(el("button", {className:"primary", type:"submit"}, submit),button(t("cancel"), () => dialog.close())));
  f.onsubmit = async event => {
    event.preventDefault();
    try { await handler(f); } catch (err) { show(err.message); }
  };
  return f;
}

function peerFields(p = {}) {
  const group = el("fieldset", {className:"peer-edit"}, el("legend",{},t("peer")),
    box("fields",
      field(t("pk"), {name:"public", value:p.publicKey || "", required:true, maxLength:44}, true),
      field("Endpoint", {name:"endpoint", value:p.endpoint || "", placeholder:"vpn.example.com:51820"}),
      field("PersistentKeepalive", {name:"keepalive", type:"number", min:0, max:65535, value:p.keepalive ?? 25}),
      field("AllowedIPs", {name:"allowed", value:(p.allowedIPs || []).join(", "), required:true, placeholder:"10.77.0.1/32, 10.77.0.3/32"}, true),
      field(t("psk"), {name:"psk", type:"password", autocomplete:"new-password", maxLength:44, placeholder:p.publicKey ? t("keep") : ""}, true)
    ),
    row(muted(""), button(t("delPeer"),() => group.remove(),"danger"))
  );
  return group;
}

function editProfile(item) {
  const c = item?.config || {};
  const gateway = c.gateway;
  const peers = box("stack", ...(c.peers || []).map(peerFields));
  const gatewayOn = el("input", {type:"checkbox", checked:!!gateway});
  const autoRoutes = el("input", {type:"checkbox", checked:!c.noRoutes, disabled:!!gateway});
  const routing = el("fieldset", {hidden:!gateway,disabled:!gateway}, text(t("gwHelp")),
    box("fields",
      field(t("lan"),{name:"lan", value:gateway?.lan || "",required:true,placeholder:"eth0"}),
      field(t("source"),{name:"source",value:gateway?.source || "",required:true,placeholder:"10.77.0.3/32"}),
      field(t("destination"),{name:"network",value:gateway?.network || "",required:true,placeholder:"192.168.50.0/24"},true)),
    check(t("forward"),el("input",{name:"forward", type:"checkbox", checked:!!gateway?.forward})),
    check("NAT · MASQUERADE",el("input",{name:"nat",type:"checkbox",checked:!!gateway?.nat}))
  );
  gatewayOn.onchange = () => {
    routing.hidden = routing.disabled = !gatewayOn.checked;
    autoRoutes.disabled = gatewayOn.checked;
    if (gatewayOn.checked) autoRoutes.checked = true;
  };
  const submit = f => {
    const data = new FormData(f);
    const name = data.get("name").trim();
    const lines = ["[Interface]", "Address = " + data.get("addresses").trim(), "MTU = " + data.get("mtu")];
    if (data.get("port")) lines.push("ListenPort = " + data.get("port"));
    if (c.dns?.length) lines.push("DNS = " + c.dns.join(", "));
    if (!autoRoutes.checked) lines.push("Table = off");
    for (const group of peers.children) {
      const value = key => group.querySelector('[name="' + key + '"]').value.trim();
      lines.push("[Peer]", "PublicKey = " + value("public"), "AllowedIPs = " + value("allowed"));
      if (value("endpoint")) lines.push("Endpoint = " + value("endpoint"));
      if (value("keepalive")) lines.push("PersistentKeepalive = " + value("keepalive"));
      if (value("psk")) lines.push("PresharedKey = " + value("psk"));
      group.querySelector('[name="psk"]').value = "";
    }
    const requestData = {name,revision:item?.revision,config:lines.join("\n"),target:data.get("target").trim()};
    if (gatewayOn.checked) requestData.gateway = {
      lan:data.get("lan"),source:data.get("source"),network:data.get("network"),
      forward:data.has("forward"),nat:data.has("nat")
    };
    return run(item ? "edit" : "new", requestData, () => {
      selected = name;
      dialog.close();
      show(t("done"));
    });
  };
  modal(item ? t("edit") + " · " + item.name : t("add"),
    form(t("save"), submit, !item ? text(t("newHelp")) : null,
      box("fields",
        field(t("name"), {name:"name", value:item?.name || "", placeholder:"wg0",readOnly:!!item,required:true,maxLength:15}),
        field(t("address"), {name:"addresses",value:(c.addresses || []).join(", "),placeholder:"10.77.0.2/32",required:true}),
        field(t("port"), {name:"port",value:c.listenPort || "",type:"number",min:0,max:65535,placeholder:"0"}),
        field("MTU",{name:"mtu",value:c.mtu || 1420,type:"number",min:576,max:9000,required:true}),
        field(t("target"), {name:"target",value:c.target || "",placeholder:"10.77.0.1:443"},true)),
      muted(t("targetHelp")),
      peers,
      actions(button(t("addPeer"),() => peers.append(peerFields()))),
      check(t("autoRoutes"),autoRoutes),
      check(t("gateway"),gatewayOn),routing
    )
  );
}

function importProfile() {
  const revisions = new Map((state.interfaces || []).map(s => [s.name,s.revision]));
  const submit = async f => {
    const data = new FormData(f);
    const file = data.get("file");
    if (file.size > 65536) throw new Error(t("size"));
    const name = data.get("name").trim();
    const target = data.get("target").trim();
    const config = await file.text();
    const revision = revisions.has(name) ? revisions.get(name) : "absent";
    await run("import",{name,config,target,revision},() => {selected=name; dialog.close();show(t("done"));});
  };
  modal(t("import"), form(t("save"),submit,
    text(t("importHelp")),field(t("file"),{type:"file",name:"file",accept:".conf",required:true}),
    field(t("name"),{name:"name",placeholder:"wg0",maxLength:15,required:true}),
    field(t("target"),{name:"target",placeholder:"10.77.0.1"}),muted(t("targetHelp")),text(t("dns"))
  ));
}

function confirmOperation(label,help,word,action,data = {}) {
  const submit = f => {
    const input = new FormData(f).get("word");
    if (input === word) return run(action,{...data,confirm:word});
  };
  modal(label,form(label,submit,text(help),field(t("type")+" "+word,{name:"word",required:true,pattern:word})));
}

function settings() {
  const upload = async f => {
    const file = new FormData(f).get("update");
    if (file.size > 16*1024*1024) throw new Error(t("size"));
    await run("upgrade",file);
  };
  modal(t("manage"), title("SynoWG " + state.version), text(t("scopeHelp")),
    text(t("upgradeHelp")),form(t("upgrade"),upload,field(t("file"),{type:"file",name:"update",accept:".swu",required:true})),
    actions(button(t("previous") + (state.previousRelease ? " · " + state.previousRelease : ""),
      () => run("helper-rollback"), "", !state.previousRelease)),
    text(t("revokeHelp")),
    actions(button(t("revoke"), () => confirmOperation(t("revoke"),t("revokeHelp"),"REVOKE","revoke")),
      button(t("purge"), () => confirmOperation(t("purge"),t("purgeHelp"),"PURGE","revoke"),"danger"))
  );
}

function issue(message) {
  const tips = [
    [/route conflict|overlap|route through|DNS server/i,"routeHelp"],
    [/another owner|name is in use|ownership/i,"ownerHelp"],
    [/service is unreachable/i,"serviceHelp"],
    [/handshake|endpoint|test address/i,"peerHelp"],
    [/kernel|module|r1000|DSM release/i,"repair"]
  ];
  const hint = tips.find(([pattern]) => pattern.test(message));
  return box("notice error", message, hint ? text(t(hint[1])) : null);
}

function diagnostics(reply) {
  modal(t("diagnostic"),
    reply.ok ? tag(t("diagnosed"),"ok") : issue(reply.error),
    text(reply.system || "DSM 7.4 · r1000"),
    reply.text ? el("pre",{},reply.text) : null
  );
}

function routes(s,action) {
  run("preview",{name:s.name},reply => {
    modal(t("preview") + " · " + s.name, text(t("previewHelp")), el("pre",{},reply.routes.join("\n")),
      actions(button(action === "restart" ? t("restart") : t("connect"),
        () => run(action,{name:s.name,revision:s.revision,token:reply.token}),"primary"),button(t("cancel"),()=>dialog.close())));
  });
}

function download(name) {
  run("export",{name},reply => {
    const link = el("a",{download:name+".redacted.conf",href:URL.createObjectURL(new Blob([reply.text],{type:"text/plain"}))});
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href),1000);
  });
}

function bytes(n) {
  let unit = 0;
  while (n >= 1024 && unit < 4) { n /= 1024; unit++; }
  return n.toLocaleString(language.value,{maximumFractionDigits:1})+" "+["B","KiB","MiB","GiB","TiB"][unit];
}
function handshake(peer) {
  if (!peer || !peer.handshake) return t("never");
  const age = nasTime()-peer.handshake;
  return peer.state==="recent" && age>=0 ? age+" "+t("seconds") : t("stale");
}
function metrics(s) {
  const peers = s.peers || [];
  const sum = key => bytes(peers.reduce((total,p)=>total+p[key],0));
  const latest = peers.reduce((found,p)=>p.handshake>(found?.handshake||0) ? p : found,null);
  const metric = (label,val,hint) => el("div",{},muted(label),el("strong",{},val),muted(hint));
  return box("metrics",
    metric(t("handshake"),s.up ? handshake(latest) : "—",latest ? stamp(latest.handshake) : ""),
    metric("RX",sum("rx"),s.type || ""),
    metric("TX",sum("tx"),"MTU "+(s.live || s.config).mtu)
  );
}
function peerPanel(s) {
  const container = box("panel",row(title(t("peers")),button(t("edit"),()=>editProfile(s),"plain",!!s.pending)));
  const live = s.peers || [];
  const peers = (s.live || s.config).peers || [];
  if (!peers.length) container.append(text(t("noPeer")));
  for (const p of peers) {
    const stat = live.find(peer=>peer.publicKey===p.publicKey);
    const status = stat?.state || "never";
    container.append(box("peer",
      row(el("h3",{},p.endpoint || t("peer")),tag(s.up ? t(status) : t("down"),stat?.state==="recent" ? "ok" : "")),
      el("code",{},p.publicKey), text("AllowedIPs · " + p.allowedIPs.join(", ")),
      row(muted("PersistentKeepalive · " + p.keepalive + " s"), muted("RX "+bytes(stat?.rx||0)+"  /  TX "+bytes(stat?.tx||0))),
      row(muted(stat?.handshake ? stamp(stat.handshake) : "—"),
        button(t("clearPSK"),()=>run("peer-clear-psk",{name:s.name,peer:p.publicKey}),"plain",!!s.pending || !!s.live))
    ));
  }
  return container;
}
function profilePanel(s) {
  const name = s.name;
  if (!s.config) return box("panel",title(name),box("notice error",s.error || t("error")),text(t("repair")));
  const c = s.config;
  const live = s.live || c;
  const pending = !!s.pending;
  const commands = actions();
  const boot = el("input",{type:"checkbox",checked:s.enabled,disabled:!s.enabled&&(!s.verified||s.draft||pending)});
  boot.onchange = () => run(boot.checked?"enable":"disable",{name});
  if (!s.up || (s.draft && !pending))
    commands.append(button(s.up?t("apply"):t("connect"),()=>routes(s,"up"),"primary",!state.active || !c.peers?.length));
  if (s.up) {
    if (!pending) commands.append(button(t("restart"),()=>routes(s,"restart")));
    commands.append(button(t("disconnect"),()=>run("down",{name})));
  }
  const service = s.service.result || "unknown";
  const panel = box("panel",
    row(box("stack", row(el("h1",{},name),tag(s.up?t("up"):t("down"),s.up?"ok":""))),commands),
    text((live.gateway?"Gateway":"Endpoint")+" · "+live.addresses.join(", ")),
    metrics(s),
    box("metricline",actions(el("h3",{},t("service")),tag(t(service),service==="reachable"?"ok":service==="unreachable"?"warn":""),
      muted((live.target || "—")+(s.service.at?" · "+stamp(s.service.at):""))),
      button(t("test"),()=>run("test",{name}),pending?"primary":"",!s.up)),
    box("metricline",check(t("boot"),boot),muted(s.verified&&!s.draft?t("verifyBoot"):t("bootHelp")))
  );
  const cards = box("stack");
  if (s.error) {
    const alert = issue(s.error);
    if (s.retry) alert.append(text(t("retry")+" "+stamp(s.retry)));
    cards.append(alert);
  }
  if (pending) {
    const left = Math.max(0,s.pending-nasTime());
    cards.append(box("notice",t("pending")+" "+left,
      actions(button(t("confirm"),()=>run("confirm",{name}),"primary",service!=="reachable"),
        button(t("cancel"),()=>run("cancel",{name})))));
  } else if (s.draft) cards.append(box("notice",t("draft"), s.live ? text(t("liveHelp")) : null));
  if (c.dns?.length) cards.append(box("notice",t("dns")));
  if (s.retry && !s.up) commands.append(button(t("cancel"),()=>run("down",{name})));
  cards.append(panel,peerPanel(s),
    box("panel stack",row(title(s.live ? t("draftKey") : t("key")),button(t("copy"),()=>copy(s.publicKey))),el("code",{},s.publicKey),
      row(el("h3",{},t("segment")),button(t("copy"),()=>copy(s.server))),el("pre",{},s.server)),
    box("panel stack",title(t("backups")),text(t("backupHelp")),
      actions(button(t("backup"),()=>run("backup",{name})),button(t("export"),()=>download(name)),
        button(t("rollback"),()=>run("rollback",{name}),"",!s.canRollback||pending)),
      ...(s.backups||[]).slice().reverse().map(id=>row(el("code",{},id),button(t("restore"),()=>run("restore",{name,id}),"",pending))),
      actions(button(t("remove"),()=>confirmOperation(t("remove"),t("removeHelp"),"PURGE","remove",{name,revision:s.revision}),"danger",s.enabled||pending)))
  );
  return cards;
}

function render() {
  menu.replaceChildren();
  if (transition) {
    main.replaceChildren(box("panel stack",text(t("accepted")),actions(button(t("check"),refresh))));
    return;
  }
  if (!state.installed) return setup();
  menu.append(button(t("diagnostic"),()=>run("doctor",{},diagnostics),"plain"),
    button(t("logs"),()=>run("logs",{},r=>modal(t("logs"),el("pre",{},r.text||t("logEmpty")))),"plain"),
    button(t("manage"),settings,"plain"));
  const items = state.interfaces || [];
  const current = items.find(s=>s.name===selected) || items[0];
  selected = current?.name || "";
  main.replaceChildren(box("statusbar",
    tag(state.moduleReady?t("ready"):t("unchecked"),state.moduleReady?"ok":""),
    button(t("preflight"),()=>run("preflight",{},()=>show(t("preflightOK"))),"plain",!state.active),
    muted((state.system || "DSM 7.4 · r1000")+" · SynoWG "+state.version)));
  if (!state.active) main.append(box("notice",t("stopped")));
  if (state.failedRelease) main.append(box("notice error",t("upgradeFailed") + " " + state.failedRelease));
  if (state.lastError) main.append(issue(state.lastError));
  const add = button(t("add"),()=>editProfile(null),"primary",!state.active);
  const importer = button(t("import"),importProfile,"importer",!state.active);
  if (!current) {
    main.append(box("panel empty",el("h1",{},t("empty")),text(t("emptyHelp")),actions(add,importer)));
    return;
  }
  const list = box("sidebar",row(title(t("tunnels")),muted(String(items.length))));
  for (const s of items) {
    const item = button("",()=>{selected=s.name;render();},"tunnel"+(s.name===selected?" chosen":""));
    item.append(box("tunnel-name",el("strong",{},s.name),el("span",{className:"dot"+(s.up?" ok":"")},s.up?t("up"):t("down"))),
      muted((s.live || s.config)?.addresses?.[0]||"—"));
    list.append(item);
  }
  list.append(add,importer);
  main.append(box("layout",list,profilePanel(current)));
}
language.onchange = () => {
  notice.hidden = true;
  notice.replaceChildren();
  localStorage.setItem("synowg-language",language.value);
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
  document.addEventListener("visibilitychange",()=>{if (!document.hidden) refresh();});
  setInterval(refresh,5000);
  refresh();
}
start();
