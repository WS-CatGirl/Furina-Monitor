/* ===== Furina Homelab Dashboard · 页面骨架 + 总览/系统/网络 ===== */
"use strict";

const $ = (id) => document.getElementById(id);

const PAGES = ["welcome", "overview", "system", "services", "docker", "ports", "firewall", "ssh", "sudo", "smb", "probes", "history", "network", "mysql", "storage", "timers"];

const state = {
  media: { videos: [], images: [] },
  lastStats: null,
  spark: null,
  sparkBuf: [],
  lastSparkPush: 0,
  services: null,
  probes: null,
  cfg: null,
};

/* ---------- 工具 ---------- */

function assetURL(name) {
  return "/assets/" + String(name).split("/").map(encodeURIComponent).join("/");
}

function pickRandom(arr) {
  if (!arr || arr.length === 0) return null;
  return arr[Math.floor(Math.random() * arr.length)];
}

function fmtBytes(bytes) {
  if (bytes === null || bytes === undefined) return "--";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let v = bytes, i = 0;
  while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
  return (v >= 100 ? v.toFixed(0) : v.toFixed(1)) + " " + units[i];
}

function fmtRate(bps) {
  if (!isFinite(bps) || bps < 0) bps = 0;
  if (bps >= 1024 * 1024) return (bps / 1024 / 1024).toFixed(2) + " MB";
  if (bps >= 1024) return (bps / 1024).toFixed(1) + " KB";
  return bps.toFixed(0) + " B";
}

function fmtUptime(sec) {
  sec = Math.floor(sec || 0);
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d > 0) return `${d} 天 ${h} 小时`;
  if (h > 0) return `${h} 小时 ${m} 分`;
  return `${m} 分钟`;
}

function pctColor(p) {
  if (p >= 90) return "var(--bad)";
  if (p >= 80) return "var(--warn)";
  return "var(--sky)";
}

/* ---------- 欢迎区 ---------- */
const WELCOMES = [
  "欢迎回来，主人～今天也要元气满满喵！",
  "Ciallo～(∠・ω< )⌒★ 今天的小服务器也在认真工作哦！",
  "欢迎回家！小芙宁娜已经把监控面板擦得亮亮的啦～",
  "主人回来啦～让我看看今天的 homelab 状态怎么样喵！",
  "欢迎光临 Furina Homelab，一切正常，随时可以开始捣鼓喵～",
  "呀，主人来啦～服务器们都在乖乖待命哦！",
  "让我们看看今天家里都发生了什么有趣的事吧～",
  "欢迎回来！先喝口水，再看一眼监控喵～",
];

const TIPS = [
  "小提示：SSH 走 49173，别用 22 哦，那边早就关掉啦～",
  "小提示：LAN 的 UFW 规则记得顺手给 tailscale0 也来一条喵～",
  "小提示：Docker 项目都放在 /home/furina/Docker 下，compose 文件别乱丢～",
  "小提示：桥接容器绑定 127.0.0.1 最安全，host 网络要慎用哦～",
  "小提示：CF Tunnel 只认域名，不认端口，2222 交给 frp 就对了～",
  "小提示：下载都进 SMB 的 downloads 目录，手机和电脑都能拿到喵～",
  "小提示：acme.sh 每天凌晨续期检查，证书到期前俩月就会自动换新～",
  "小提示：想看完整家底？翻一翻 homelab.md 喵～",
];

function greetingFor(hour) {
  if (hour >= 5 && hour < 8) return "早安呀，主人～ ☀️";
  if (hour >= 8 && hour < 11) return "上午好～今天也要加油喵！ ☕";
  if (hour >= 11 && hour < 13) return "中午好～记得按时吃饭哦 🍚";
  if (hour >= 13 && hour < 17) return "下午好～犯困的话就摸摸鱼吧 🐟";
  if (hour >= 17 && hour < 19) return "傍晚好～天色渐晚啦 🌆";
  if (hour >= 19 && hour < 23) return "晚上好～今天辛苦啦 🌙";
  return "夜深了喵……早点休息，别熬太晚哦 🌌";
}

function tickClock() {
  const now = new Date();
  const clock = $("clock");
  if (clock) clock.textContent = now.toLocaleTimeString("zh-CN", { hour12: false });
  const date = $("date");
  if (date) date.textContent = now.toLocaleDateString("zh-CN", {
    year: "numeric", month: "long", day: "numeric", weekday: "long",
  });
  const sideTime = $("sideTime");
  if (sideTime) sideTime.textContent = now.toLocaleTimeString("zh-CN", { hour12: false, hour: "2-digit", minute: "2-digit" });
  const wClock = $("wClock");
  if (wClock) wClock.textContent = now.toLocaleTimeString("zh-CN", { hour12: false });
}

/* ---------- 站点配置（模板化：品牌/头像/模块开关） ---------- */
async function loadConfig() {
  try {
    const res = await fetch("/api/config", { cache: "no-store" });
    if (res.ok) state.cfg = await res.json();
  } catch (e) {
    state.cfg = null;
  }
  applyConfig();
}

function isModuleSet() {
  const cfg = state.cfg;
  if (!cfg || !Array.isArray(cfg.modules) || cfg.modules.length === 0) return null;
  return new Set(cfg.modules);
}

const CAP_MAP = {
  docker: "docker",
  firewall: "ufw",
  smb: "smb",
  mysql: "mysql",
  services: "agent",
  ports: "agent",
  ssh: "agent",
  sudo: "agent",
  timers: "agent",
};

function capAllows(page) {
  const cfg = state.cfg;
  if (!cfg || !cfg.capabilities) return true;
  const key = CAP_MAP[page];
  if (!key) return true;
  return cfg.capabilities[key] !== false;
}

function isModuleEnabled(page) {
  const set = isModuleSet();
  if (set && !set.has(page)) return false;
  return capAllows(page);
}

function firstEnabledPage() {
  const set = isModuleSet();
  if (!set) return "overview";
  for (const p of PAGES) {
    if (set.has(p)) return p;
  }
  return "overview";
}

function applyConfig() {
  const cfg = state.cfg;
  document.title = (cfg && cfg.title) || "Furina Homelab";
  const bt = $("brandText");
  if (bt) {
    bt.innerHTML = esc((cfg && cfg.brand) || "Furina") + "<span>" + esc((cfg && cfg.brandSub) || "Homelab") + "</span>";
  }
  const enabled = isModuleSet();
  document.querySelectorAll(".nav-item").forEach((el) => {
    const p = el.dataset.page;
    const show = (!enabled || enabled.has(p)) && capAllows(p);
    el.style.display = show ? "" : "none";
  });
  document.querySelectorAll(".nav-group").forEach((g) => {
    const items = Array.from(g.querySelectorAll(".nav-item"));
    const visible = items.some((i) => i.style.display !== "none");
    g.style.display = visible ? "" : "none";
  });
  const dockerOK = !cfg || !cfg.capabilities || cfg.capabilities.docker !== false;
  const dockCard = $("cardDocker");
  if (dockCard) dockCard.style.display = dockerOK ? "" : "none";
  // 低带宽模式：云电脑/手机流量下关视频背景、降低刷新频率
  state.lowBW = !!(cfg && cfg.lowBandwidth);
}

function pickAvatarURL() {
  const cfg = state.cfg;
  if (cfg && cfg.avatar) return cfg.avatar;
  const img = pickRandom(state.media.images);
  return img ? assetURL(img.name) : "";
}

async function loadMedia() {
  try {
    const res = await fetch("/api/media", { cache: "no-store" });
    state.media = await res.json();
  } catch (e) {
    state.media = { videos: [], images: [] };
  }
}

function initHero() {
  $("greeting").textContent = greetingFor(new Date().getHours());
  $("welcome").textContent = pickRandom(WELCOMES);
  $("tip").textContent = pickRandom(TIPS);
  tickClock();
  setInterval(tickClock, 1000);

  const avURL = pickAvatarURL();
  const avatar = $("avatar");
  if (avURL) {
    avatar.src = avURL;
    avatar.alt = "avatar";
  } else {
    avatar.style.display = "none";
  }
}



/* ---------- 欢迎页（背景欣赏） ---------- */
function initWelcomePage() {
  const avURL = pickAvatarURL();
  const av = $("wAvatar");
  if (av) {
    if (avURL) { av.src = avURL; av.alt = "avatar"; }
    else { av.style.display = "none"; }
  }
  const t = $("wTitle"); if (t) t.textContent = pickRandom(WELCOMES);
  const g = $("wGreet"); if (g) g.textContent = greetingFor(new Date().getHours()) + "，欢迎回来～";
  const tip = $("wTip"); if (tip) tip.textContent = "💡 " + pickRandom(TIPS);
  tickClock();
}

/* ---------- 欢迎横幅 ---------- */
function initWelcomeBanner() {
  const mask = $("welcomeMask");
  if (!mask) return;
  if (currentPage() !== "welcome") return;
  mask.classList.remove("hide");
  mask.style.display = "flex";

  const avURL = pickAvatarURL();
  const av = $("wbAvatar");
  if (av) {
    if (avURL) { av.src = avURL; av.alt = "avatar"; }
    else { av.style.display = "none"; }
  }

  $("wbTitle").textContent = pickRandom(WELCOMES);
  $("wbGreet").textContent = greetingFor(new Date().getHours()) + " 欢迎回来，旅行者～";
  $("wbTip").textContent = "💡 " + pickRandom(TIPS);

  const close = () => {
    mask.classList.add("hide");
    setTimeout(() => { mask.style.display = "none"; }, 320);
  };
  const bc = $("wbClose"); if (bc) bc.addEventListener("click", close);
  const sk = $("wbSkip"); if (sk) sk.addEventListener("click", close);
  const en = $("wbEnter"); if (en) en.addEventListener("click", close);
  mask.addEventListener("click", (e) => { if (e.target === mask) close(); });
}

/* ---------- 动态背景 ---------- */
// ---------- 动态背景（手动切换 + 自动/循环模式） ----------
let bgTracks = [];
let bgIndex = -1;
let bgMode = "auto";      // "auto" = 播完自动下一张；"loop" = 单曲循环
let bgSwitching = false;

function bgApplyMode() {
  const video = $("bgVideo");
  const btn = $("wsMode");
  if (video) video.loop = bgMode === "loop";
  if (btn) btn.textContent = bgMode === "loop" ? "🔁 循环播放" : "▶ 自动下一张";
  try { localStorage.setItem("fh_bg_mode", bgMode); } catch (e) {}
}

function bgShowImage() {
  const fallback = $("bgFallback");
  const images = (state.media && state.media.images) || [];
  const img = pickRandom(images);
  if (!fallback || !img) return;
  fallback.style.backgroundImage = `url("${assetURL(img.name)}")`;
  fallback.style.opacity = "1";
}

function bgPlay(i) {
  const video = $("bgVideo");
  const fallback = $("bgFallback");
  if (!video || !bgTracks.length) { bgShowImage(); return; }
  if (bgSwitching) return;
  bgSwitching = true;
  const n = bgTracks.length;
  bgIndex = ((i % n) + n) % n;
  video.classList.remove("show");

  const onReady = () => {
    video.removeEventListener("canplay", onReady);
    video.play().then(() => {
      video.classList.add("show");
      if (fallback) fallback.style.opacity = "0";
      bgSwitching = false;
    }).catch(() => { bgSwitching = false; bgShowImage(); });
  };
  video.addEventListener("canplay", onReady);
  video.src = assetURL(bgTracks[bgIndex].name);
  video.load();
  bgApplyMode();

  setTimeout(() => {
    if (bgSwitching && !video.classList.contains("show")) bgShowImage();
  }, 4000);
}

function bgNext() { bgPlay(bgIndex + 1); }
function bgPrev() { bgPlay(bgIndex - 1); }
function bgSetMode(mode) { bgMode = mode === "loop" ? "loop" : "auto"; bgApplyMode(); }

function initBackground() {
  const video = $("bgVideo");
  bgTracks = (state.media && state.media.videos) ? state.media.videos.slice() : [];
  try {
    const saved = localStorage.getItem("fh_bg_mode");
    if (saved === "loop" || saved === "auto") bgMode = saved;
  } catch (e) {}

  const prev = $("wsPrev"), next = $("wsNext"), modeBtn = $("wsMode");
  if (prev) prev.onclick = bgPrev;
  if (next) next.onclick = bgNext;
  if (modeBtn) modeBtn.onclick = () => bgSetMode(bgMode === "loop" ? "auto" : "loop");

  const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  if (reduced || !bgTracks.length) { bgShowImage(); return; }

  if (video) {
    video.addEventListener("error", () => {
      video.classList.remove("show");
      bgSwitching = false;
      bgShowImage();
    });
    video.addEventListener("ended", () => {
      if (bgMode === "auto") bgNext();
    });
  }

  bgShowImage();
  bgPlay(Math.floor(Math.random() * bgTracks.length));
}

/* ---------- 路由 ---------- */
function currentPage() {
  const raw = location.hash || "";
  if (!raw) return "welcome";
  const h = raw.replace(/^#\/?/, "").split("/")[0];
  return PAGES.includes(h) ? h : "overview";
}

let welcomeBannerShown = false;

function route() {
  let page = currentPage();
  if (!isModuleEnabled(page)) {
    page = firstEnabledPage();
    if (location.hash !== "#/" + page) {
      location.replace("#/" + page);
    }
  }
  const wm = $("welcomeMask");
  if (wm && page !== "overview") { wm.classList.add("hide"); wm.style.display = "none"; }
  if (PROTECTED_PAGES.indexOf(page) >= 0 && !isLoggedIn()) {
    showAuthGate(page);
    return;
  }
  hideAuthGate();
  PAGES.forEach((p) => {
    const v = $("view-" + p);
    if (v) v.hidden = p !== page;
  });
  document.querySelectorAll(".nav-item").forEach((a) => {
    a.classList.toggle("active", a.dataset.page === page);
  });
  closeSidebar();
  if (state.lastStats) renderAll(state.lastStats);
  if (page === "welcome") initWelcomePage();
  if (page === "welcome" && !welcomeBannerShown) { welcomeBannerShown = true; initWelcomeBanner(); }
  if (page === "services") loadServices();
  if (page === "ports") loadPorts();
  if (page === "smb") loadSmb();
  if (page === "firewall") loadFirewall();
  if (page === "ssh") loadSsh();
  if (page === "sudo") loadSudo();
  if (page === "probes") loadProbes();
  if (page === "history") loadHistory();
  if (page === "mysql") loadMySQL();
  if (page === "storage") loadStorage();
  if (page === "timers") loadTimers();
  if (page === "network") loadDevices();
  if (page === "probes") loadProbes();
  scheduleStats();
}

function navigate(page) {
  if (location.hash !== "#/" + page) {
    location.hash = "#/" + page;
  } else {
    route();
  }
}

/* ---------- 侧栏 ---------- */
function openSidebar() {
  $("sidebar").classList.add("open");
  $("sideMask").classList.add("show");
}
function closeSidebar() {
  $("sidebar").classList.remove("open");
  $("sideMask").classList.remove("show");
}

/* ---------- 渲染：通用 ---------- */
function renderCores(el, vals, maxH) {
  if (!el) return;
  if (el.children.length !== vals.length) {
    el.innerHTML = vals.map(() => '<div class="core" style="height:4px"></div>').join("");
  }
  vals.forEach((p, i) => {
    const c = el.children[i];
    if (!c) return;
    c.style.height = Math.max(4, Math.min(maxH, (p / 100) * maxH)) + "px";
    c.style.background = `linear-gradient(180deg, ${pctColor(p)}, var(--violet))`;
  });
}

function renderDiskList(el, disks) {
  if (!el) return;
  el.innerHTML = (disks || []).map((d) => {
    const pct = Math.min(100, d.percent);
    return `
      <div class="disk-item">
        <div class="disk-top"><span>${d.path}</span><b>${fmtBytes(d.used)} / ${fmtBytes(d.total)} · ${pct.toFixed(0)}%</b></div>
        <div class="disk-bar"><div class="disk-fill" style="width:${pct}%;${pct >= 95 ? "background:linear-gradient(90deg,var(--bad),var(--warn))" : pct >= 85 ? "background:linear-gradient(90deg,var(--warn),var(--sky))" : ""}"></div></div>
      </div>`;
  }).join("") || '<div class="disk-item"><div class="disk-top"><span>/</span><b>无数据</b></div></div>';
}

function renderDonut(el, pctEl, pct) {
  if (pctEl) pctEl.textContent = pct.toFixed(0);
  if (el) {
    const deg = Math.max(0, Math.min(360, (pct / 100) * 360));
    el.style.background = `conic-gradient(var(--sky) 0deg, var(--violet) ${deg}deg, rgba(255,255,255,0.08) ${deg}deg)`;
  }
}

function renderTemp(st, ids) {
  const t = st.temp || {};
  const val = $(ids.val), zone = $(ids.zone), fill = $(ids.fill), stEl = $(ids.state);
  if (!val) return;
  if (t.temp > 0) {
    val.textContent = t.temp.toFixed(0);
    val.style.color = t.temp >= 80 ? "var(--bad)" : t.temp >= 65 ? "var(--warn)" : "";
    if (zone) zone.textContent = (t.zone || "THERMAL").toUpperCase();
    if (fill) fill.style.width = Math.max(0, Math.min(100, ((t.temp - 20) / 80) * 100)) + "%";
    if (stEl) {
      let label = "正常", color = "var(--ok)";
      if (t.temp >= 80) { label = "烫烫烫！"; color = "var(--bad)"; }
      else if (t.temp >= 65) { label = "有点热"; color = "var(--warn)"; }
      stEl.textContent = label;
      stEl.style.color = color;
    }
  } else {
    val.textContent = "--";
    if (stEl) stEl.textContent = "无传感器";
  }
}

function renderNetHeads(st, ids) {
  const net = st.net || {};
  if (ids.rx) $(ids.rx).textContent = fmtRate(net.rx_rate || 0);
  if (ids.tx) $(ids.tx).textContent = fmtRate(net.tx_rate || 0);
  if (ids.rxTotal) $(ids.rxTotal).textContent = fmtBytes(net.rx_total || 0);
  if (ids.txTotal) $(ids.txTotal).textContent = fmtBytes(net.tx_total || 0);
}

/* ---------- 渲染：总览 ---------- */
function renderOverview(st) {
  $("cpuModel").textContent = (st.cpu.model || "CPU").replace(/\s+/g, " ").trim();
  $("cpuPct").textContent = st.cpu.percent.toFixed(1);
  renderCores($("cpuCores"), st.cpu.per_core || [], 46);

  renderDonut($("memDonut"), $("memPct"), st.mem.percent);
  $("memUsed").textContent = fmtBytes(st.mem.used);
  $("memTotal").textContent = fmtBytes(st.mem.total);
  $("memSwap").textContent = st.mem.swap_total > 0
    ? `${fmtBytes(st.mem.swap_used)} / ${fmtBytes(st.mem.swap_total)}` : "未启用";

  renderDiskList($("diskList"), st.disk);

  $("load1").textContent = st.load[0].toFixed(2);
  $("load5").textContent = st.load[1].toFixed(2);
  $("load15").textContent = st.load[2].toFixed(2);

  renderTemp(st, { val: "tempVal", zone: "tempZone", fill: "tempFill", state: "tempState" });

  renderNetHeads(st, { rx: "netRx", tx: "netTx", rxTotal: "netRxTotal", txTotal: "netTxTotal" });
  drawNetChart("netChart", "netPeak", (st.net || {}).history || []);

  const dock = st.docker || { containers: [] };
  $("dockRunning").textContent = dock.running || 0;
  $("dockTotal").textContent = dock.total || 0;
  const list = $("dockerList");
  list.innerHTML = (dock.containers || []).map((c) => {
    let cls = "other";
    if (c.state === "running") cls = "run";
    else if (c.state === "exited" || c.state === "created") cls = "stop";
    return `
      <div class="docker-item">
        <span class="st-dot ${cls}"></span>
        <div style="min-width:0">
          <div class="docker-name">${c.name}</div>
          <div class="docker-status">${c.status || c.state}</div>
        </div>
      </div>`;
  }).join("") || '<div class="docker-item"><span class="st-dot stop"></span><div class="docker-name">暂无容器</div></div>';

  const stoppedCount = (dock.containers || []).filter((c) => c.state !== "running").length;
  const dkCard = $("cardDocker");
  if (dkCard) dkCard.classList.toggle("has-stopped", stoppedCount > 0);

  applyHealth(st);
  paintSparks();
}

/* ---------- 渲染：系统 ---------- */
function renderSystem(st) {
  $("sysCpuModel").textContent = (st.cpu.model || "CPU").replace(/\s+/g, " ").trim();
  $("sysCpuPct").textContent = st.cpu.percent.toFixed(1);
  renderCores($("sysCpuCores"), st.cpu.per_core || [], 110);

  renderDonut($("sysMemDonut"), $("sysMemPct"), st.mem.percent);
  $("sysMemUsed").textContent = fmtBytes(st.mem.used);
  $("sysMemTotal").textContent = fmtBytes(st.mem.total);
  $("sysMemSwap").textContent = st.mem.swap_total > 0
    ? `${fmtBytes(st.mem.swap_used)} / ${fmtBytes(st.mem.swap_total)}` : "未启用";

  renderDiskList($("sysDiskList"), st.disk);

  $("sysLoad1").textContent = st.load[0].toFixed(2);
  $("sysLoad5").textContent = st.load[1].toFixed(2);
  $("sysLoad15").textContent = st.load[2].toFixed(2);

  renderTemp(st, { val: "sysTempVal", zone: "sysTempZone", fill: "sysTempFill", state: "sysTempState" });
  drawNetChart("sysNetChart", "sysNetPeak", (st.net || {}).history || []);

  $("sysUptime").textContent = fmtUptime(st.uptime);
}

/* ---------- 渲染：网络 ---------- */
function renderNetwork(st) {
  const net = st.net || {};
  $("pageNetRx").textContent = fmtRate(net.rx_rate || 0);
  $("pageNetTx").textContent = fmtRate(net.tx_rate || 0);
  $("pageNetRxTotal").textContent = fmtBytes(net.rx_total || 0);
  $("pageNetTxTotal").textContent = fmtBytes(net.tx_total || 0);
  drawNetChart("pageNetChart", "pageNetPeak", net.history || []);
}

async function loadDevices() {
  const tbody = document.querySelector("#devicesTable tbody");
  const sub = $("devicesSub");
  if (!tbody) return;
  if (!isLoggedIn()) {
    tbody.innerHTML = '<tr><td colspan="4" class="muted">需登录后查看</td></tr>';
    if (sub) sub.textContent = "ARP 邻居表 · 需登录";
    return;
  }
  try {
    const res = await fetch("/api/devices", { cache: "no-store" });
    if (res.status === 401) {
      tbody.innerHTML = '<tr><td colspan="4" class="muted">需登录后查看</td></tr>';
      return;
    }
    if (!res.ok) throw new Error("HTTP " + res.status);
    const list = await res.json();
    if (!Array.isArray(list) || list.length === 0) {
      tbody.innerHTML = '<tr><td colspan="4" class="muted">暂无 ARP 记录</td></tr>';
      if (sub) sub.textContent = "ARP 邻居表 · 空";
      return;
    }
    if (sub) sub.textContent = "ARP 邻居表 · " + list.length + " 台";
    tbody.innerHTML = list.map((d) =>
      "<tr><td>" + esc(d.ip) + '</td><td class="mono">' + esc(d.mac) + "</td><td>" + esc(d.dev) + "</td><td>" + esc(d.state) + "</td></tr>"
    ).join("");
  } catch (e) {
    tbody.innerHTML = '<tr><td colspan="4" class="muted">加载失败</td></tr>';
  }
}

function renderAll(st) {
  const page = currentPage();
  if (page === "overview") renderOverview(st);
  else if (page === "system") renderSystem(st);
  else if (page === "network") renderNetwork(st);
  else if (page === "docker") renderDocker(st);
}

/* ---------- 网络折线 ---------- */
function drawNetChart(canvasId, peakId, history) {
  const canvas = $(canvasId);
  if (!canvas || canvas.clientWidth === 0) return;
  const dpr = window.devicePixelRatio || 1;
  const cssW = canvas.clientWidth;
  const cssH = canvas.clientHeight || 118;
  if (canvas.width !== Math.round(cssW * dpr) || canvas.height !== Math.round(cssH * dpr)) {
    canvas.width = Math.round(cssW * dpr);
    canvas.height = Math.round(cssH * dpr);
  }
  const ctx = canvas.getContext("2d");
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.clearRect(0, 0, cssW, cssH);

  const pad = { l: 6, r: 6, t: 6, b: 6 };
  const w = cssW - pad.l - pad.r;
  const h = cssH - pad.t - pad.b;

  ctx.strokeStyle = "rgba(160,220,255,0.1)";
  ctx.lineWidth = 1;
  for (let i = 1; i <= 3; i++) {
    const y = pad.t + (h / 4) * i;
    ctx.beginPath(); ctx.moveTo(pad.l, y); ctx.lineTo(pad.l + w, y); ctx.stroke();
  }

  if (!history || history.length < 2) {
    ctx.fillStyle = "rgba(168,195,217,0.6)";
    ctx.font = "12px sans-serif";
    ctx.fillText("正在采集网络数据…", pad.l + 8, pad.t + h / 2 + 4);
    return;
  }

  const maxV = Math.max(1, ...history.map((p) => Math.max(p.rx, p.tx)));
  const n = history.length;
  const step = w / Math.max(1, n - 1);
  const xOf = (i) => pad.l + i * step;
  const yOf = (v) => pad.t + h - (v / maxV) * (h - 4);

  const drawLine = (key, color, fillA) => {
    ctx.beginPath();
    history.forEach((p, i) => {
      const x = xOf(i), y = yOf(Math.max(0, p[key] || 0));
      if (i === 0) ctx.moveTo(x, y); else ctx.lineTo(x, y);
    });
    ctx.strokeStyle = color;
    ctx.lineWidth = 1.8;
    ctx.lineJoin = "round";
    ctx.stroke();

    ctx.lineTo(xOf(n - 1), pad.t + h);
    ctx.lineTo(xOf(0), pad.t + h);
    ctx.closePath();
    const g = ctx.createLinearGradient(0, pad.t, 0, pad.t + h);
    g.addColorStop(0, fillA);
    g.addColorStop(1, "rgba(0,0,0,0)");
    ctx.fillStyle = g;
    ctx.fill();
  };

  drawLine("rx", "rgba(125,211,252,0.95)", "rgba(125,211,252,0.28)");
  drawLine("tx", "rgba(167,139,250,0.95)", "rgba(167,139,250,0.22)");

  const peak = $(peakId);
  if (peak) peak.textContent = "峰值 " + fmtRate(maxV) + "/s";
}

/* ---------- 拉取 ---------- */
async function fetchStats() {
  try {
    const res = await fetch("/api/stats", { cache: "no-store" });
    if (!res.ok) throw new Error("HTTP " + res.status);
    const st = await res.json();
    state.lastStats = st;
    renderAll(st);
    $("sideHost").textContent = st.hostname || "furina-homelab";
  } catch (e) {
    // 静默，下轮重试
  }
}

/* ---------- 第六阶段：登录 ---------- */
const PROTECTED_PAGES = ["services", "docker", "ports", "firewall", "ssh", "sudo", "smb", "probes", "history", "mysql", "storage", "timers"];
let authToken = localStorage.getItem("fh_token") || "";
let authUser = localStorage.getItem("fh_user") || "";

function isLoggedIn() { return !!authToken; }

function clearAuth() {
  authToken = ""; authUser = "";
  localStorage.removeItem("fh_token");
  localStorage.removeItem("fh_user");
}
function saveAuth(tok, user) {
  authToken = tok; authUser = user;
  localStorage.setItem("fh_token", tok);
  localStorage.setItem("fh_user", user);
}

const _nativeFetch = window.fetch.bind(window);
window.fetch = function (resource, opts) {
  opts = opts || {};
  const h = Object.assign({}, opts.headers || {});
  if (authToken) h["Authorization"] = "Bearer " + authToken;
  opts.headers = h;
  return _nativeFetch(resource, opts).then((r) => {
    if (r.status === 401 && String(resource).indexOf("/api/login") === -1) {
      clearAuth();
      showLogin();
      updateAuthUI();
    }
    return r;
  });
};

function showLogin() { const o = $("loginOverlay"); if (o) o.classList.add("show"); const u = $("loginUser"); if (u) u.focus(); }
function hideLogin() { const o = $("loginOverlay"); if (o) o.classList.remove("show"); }

let loginBusy = false;
async function doLogin() {
  if (loginBusy) return;
  const userEl = $("loginUser"), passEl = $("loginPass");
  const btn = $("loginBtn"), err = $("loginErr");
  const user = userEl ? userEl.value.trim() : "";
  const pass = passEl ? passEl.value : "";
  if (!user || !pass) { if (err) err.textContent = "请输入用户名和密码"; return; }
  loginBusy = true;
  if (btn) btn.disabled = true;
  if (err) { err.textContent = "正在验证…"; err.style.color = ""; }

  let lastMsg = "";
  for (let attempt = 1; attempt <= 2; attempt++) {
    const ctrl = (typeof AbortController !== "undefined") ? new AbortController() : null;
    const timer = ctrl ? setTimeout(() => { try { ctrl.abort(); } catch (e) {} }, 10000) : null;
    try {
      const r = await fetch("/api/login", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ username: user, password: pass }),
        signal: ctrl ? ctrl.signal : undefined,
      });
      let d = null;
      try { d = await r.json(); } catch (e) { d = null; }
      if (!d) throw new Error("HTTP " + r.status);
      if (!d.ok) {
        if (err) { err.textContent = d.error || "登录失败"; err.style.color = "var(--bad)"; }
        lastMsg = "";
        break;
      }
      saveAuth(d.token, d.user || user);
      if (err) { err.textContent = ""; err.style.color = ""; }
      hideLogin();
      if (passEl) passEl.value = "";
      updateAuthUI();
      loadHealthExtra();
      loadEvents();
      loadDevices();
      route();
      lastMsg = "";
      break;
    } catch (e) {
      const aborted = e && (e.name === "AbortError" || String(e).indexOf("abort") >= 0);
      lastMsg = aborted ? "登录请求超时" : "网络错误";
      try { console.warn("[login] attempt " + attempt + " failed: " + lastMsg, e); } catch (x) {}
    } finally {
      if (timer) clearTimeout(timer);
    }
  }
  if (lastMsg && err) {
    err.textContent = lastMsg + "，已自动重试仍失败，请检查网络或改用局域网地址";
    err.style.color = "var(--bad)";
  }
  loginBusy = false;
  if (btn) btn.disabled = false;
}

function doLogout() {
  fetch("/api/logout", { method: "POST" }).catch(() => {});
  clearAuth();
  state.services = null;
  state.probes = null;
  state.spark = null;
  applyHealth();
  loadEvents();
  updateAuthUI();
  location.hash = "#/overview";
  route();
}

function updateAuthUI() {
  const el = $("authState");
  if (!el) return;
  el.innerHTML = isLoggedIn()
    ? "👤 " + esc(authUser || "已登录") + ' <a href="#" id="logoutLink">退出</a>'
    : "👤 访客 " + '<a href="#" id="loginLink">登录</a>';
  const lk = $("logoutLink");
  if (lk) lk.onclick = (e) => { e.preventDefault(); doLogout(); };
  const l2 = $("loginLink");
  if (l2) l2.onclick = (e) => { e.preventDefault(); showLogin(); };
}

/* ---------- 启动 ---------- */
(async () => {
  await loadConfig();
  await loadMedia();
  if (state.cfg && (state.cfg.bgVideo === false || state.cfg.lowBandwidth)) {
    state.media.videos = [];
  }
  initHero();
  initWelcomeBanner();
  initBackground();

  window.addEventListener("hashchange", route);
  $("menuBtn").addEventListener("click", () => {
    if (document.body.classList.contains("sb-collapsed")) {
      document.body.classList.remove("sb-collapsed");
      try { localStorage.setItem("fh_sb_collapsed", "0"); } catch (e) {}
    } else {
      openSidebar();
    }
  });
  $("sideMask").addEventListener("click", closeSidebar);
  const _loginBtn = $("loginBtn");
  if (_loginBtn) _loginBtn.addEventListener("click", doLogin);
  const _passEl = $("loginPass");
  if (_passEl) _passEl.addEventListener("keydown", (e) => { if (e.key === "Enter") doLogin(); });
  const _userEl = $("loginUser");
  if (_userEl) _userEl.addEventListener("keydown", (e) => { if (e.key === "Enter") doLogin(); });
  const _closeBtn = $("loginClose");
  if (_closeBtn) _closeBtn.addEventListener("click", hideLogin);
  const _ov = $("loginOverlay");
  if (_ov) _ov.addEventListener("click", (e) => { if (e.target === _ov) hideLogin(); });
  updateAuthUI();

  // 首页卡片点击跳转
  document.querySelectorAll("[data-goto]").forEach((card) => {
    card.addEventListener("click", () => navigate(card.dataset.goto));
  });

  // 侧栏收起
  try {
    if (localStorage.getItem("fh_sb_collapsed") === "1") document.body.classList.add("sb-collapsed");
  } catch (e) {}
  const sbBtn = $("sbCollapse");
  if (sbBtn) {
    sbBtn.addEventListener("click", () => {
      document.body.classList.toggle("sb-collapsed");
      try { localStorage.setItem("fh_sb_collapsed", document.body.classList.contains("sb-collapsed") ? "1" : "0"); } catch (e) {}
    });
  }

  route();
  fetchStats();
  loadSparks();
  loadHealthExtra();
  setInterval(loadSparks, 60000);
  setInterval(loadHealthExtra, 30000);
  const agBtn = $("agLogin");
  if (agBtn) agBtn.addEventListener("click", showLogin);
  loadEvents();
  setInterval(loadEvents, 300000);
  scheduleStats();

  window.addEventListener("resize", () => {
    if (state.lastStats) renderAll(state.lastStats);
  });
})();


/* ---------- 第二阶段：服务 / Docker / 端口 / SMB ---------- */
function esc(s) {
  return String(s == null ? "" : s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

function loadServices() {
  fetch("/api/services")
    .then((r) => r.json())
    .then((list) => {
      const box = $("servicesChips");
      if (!box) return;
      if (!Array.isArray(list) || list.length === 0) {
        box.innerHTML = '<span class="muted">没有运行中的服务</span>';
        return;
      }
      box.innerHTML = list
        .map((s) => '<span class="chip" title="' + esc(s.description || "") + '">' + esc(String(s.name || "").replace(/\.service$/, "")) + "</span>")
        .join("");
      const c = $("servicesCount");
      if (c) c.textContent = list.length + " 个";
    })
    .catch(() => {});
}

function loadPorts() {
  fetch("/api/ports")
    .then((r) => r.json())
    .then((list) => {
      const body = $("portsBody");
      if (!body) return;
      if (!Array.isArray(list) || list.length === 0) {
        body.innerHTML = '<tr><td colspan="5" class="muted">没有监听端口</td></tr>';
        return;
      }
      list.sort((a, b) => Number(a.port) - Number(b.port));
      body.innerHTML = list
        .map(
          (p) =>
            "<tr><td>" + esc(p.addr) + "</td><td>" + esc(p.port) + "</td><td>" + esc(p.proto) + "</td><td>" +
            esc(p.proc || "-") + "</td><td>" + esc(p.pid || "-") + "</td></tr>"
        )
        .join("");
      const c = $("portsCount");
      if (c) c.textContent = list.length + " 个";
    })
    .catch(() => {});
}

function loadSmb() {
  fetch("/api/smb")
    .then((r) => r.json())
    .then((d) => {
      const body = $("smbBody");
      if (!body) return;
      const sessions = d && d.sessions ? Object.values(d.sessions) : [];
      if (!sessions.length) {
        body.innerHTML = '<tr><td colspan="5" class="muted">没有在线会话</td></tr>';
        return;
      }
      body.innerHTML = sessions
        .map(
          (s) =>
            "<tr><td>" + esc(s.username) + "</td><td>" + esc(s.remote_host || s.remote_addr || "-") + "</td><td>" +
            esc(s.protocol || "-") + "</td><td>" + esc(s.encryption || "-") + "</td><td>" +
            esc(String(s.creation_time || "").replace("T", " ").slice(0, 19)) + "</td></tr>"
        )
        .join("");
      const c = $("smbCount");
      if (c) c.textContent = sessions.length + " 个";
    })
    .catch(() => {});
}

function renderDocker(st) {
  const body = $("dockerBody");
  if (!body) return;
  const ds = (st && st.docker) || { containers: [] };
  const list = ds.containers || [];
  const c = $("dockerCount");
  if (c) c.textContent = ds.running + "/" + ds.total;
  if (!list.length) {
    body.innerHTML = '<tr><td colspan="6" class="muted">没有容器</td></tr>';
    return;
  }
  body.innerHTML = list
    .map(
      (x) =>
        "<tr><td>" + esc(x.name) + '</td><td class="muted">' + esc(x.image) + "</td><td>" +
        (x.state === "running" ? '<span class="state on">running</span>' : '<span class="state off">' + esc(x.state) + "</span>") +
        "</td><td>" + esc(x.network || "-") + "</td><td>" + esc((x.ports || []).map(esc).join(" / ") || "-") +
        "</td><td>" + esc((x.access || []).map(esc).join(" / ") || "-") + "</td></tr>"
    )
    .join("");
}


/* ---------- 第三阶段：安全审计 ---------- */
function loadFirewall() {
  fetch("/api/ufw")
    .then((r) => r.json())
    .then((d) => {
      const sum = $("ufwSummary");
      const body = $("ufwBody");
      if (!sum || !body) return;
      const active = d && d.active;
      const st = $("ufwState");
      if (st) st.innerHTML = active ? '<span class="badge-on">active</span>' : '<span class="badge-off">inactive</span>';
      sum.innerHTML =
        '<div class="kv"><span>状态</span><b class="' + (active ? "badge-on" : "badge-off") + '">' + (active ? "运行中" : "未启用") + "</b></div>" +
        '<div class="kv"><span>默认策略</span><b>' + esc((d && d.default) || "-") + "</b></div>" +
        '<div class="kv"><span>规则数</span><b>' + ((d && d.rules) ? d.rules.length : 0) + "</b></div>";
      const rules = (d && d.rules) || [];
      if (!rules.length) {
        body.innerHTML = '<tr><td colspan="5" class="muted">没有规则</td></tr>';
        return;
      }
      body.innerHTML = rules
        .map(
          (x) =>
            "<tr><td>" + esc(x.num) + "</td><td>" + esc(x.to) + "</td><td>" + esc(x.action) + "</td><td>" +
            esc(x.from || "Anywhere") + "</td><td>" + esc(x.comment || "-") + "</td></tr>"
        )
        .join("");
      const c = $("ufwCount");
      if (c) c.textContent = rules.length + " 条";
    })
    .catch(() => {});
}

function loadSsh() {
  fetch("/api/ssh-sessions")
    .then((r) => r.json())
    .then((list) => {
      const body = $("sshSessionsBody");
      if (!body) return;
      if (!Array.isArray(list) || !list.length) {
        body.innerHTML = '<tr><td colspan="6" class="muted">没有在线会话</td></tr>';
      } else {
        body.innerHTML = list
          .map(
            (s) =>
              "<tr><td>" + esc(s.user) + "</td><td>" + esc(s.tty) + "</td><td>" + esc(s.host || "-") +
              "</td><td>" + esc(s.login) + "</td><td>" + esc(s.idle) + "</td><td>" + esc(s.pid || "-") + "</td></tr>"
          )
          .join("");
      }
      const c = $("sshSessionCount");
      if (c) c.textContent = (Array.isArray(list) ? list.length : 0) + " 个";
    })
    .catch(() => {});

  fetch("/api/ssh-keys")
    .then((r) => r.json())
    .then((list) => {
      const body = $("sshKeysBody");
      if (!body) return;
      if (!Array.isArray(list) || !list.length) {
        body.innerHTML = '<tr><td colspan="4" class="muted">没有公钥</td></tr>';
      } else {
        body.innerHTML = list
          .map(
            (k) =>
              "<tr><td>" + esc(k.user) + "</td><td>" + esc(k.type) + "</td><td class=\"cmd-cell\">" +
              esc(k.fingerprint) + "</td><td>" + esc(k.comment || "-") + "</td></tr>"
          )
          .join("");
      }
      const c = $("sshKeyCount");
      if (c) c.textContent = (Array.isArray(list) ? list.length : 0) + " 个";
    })
    .catch(() => {});
}

function loadSudo() {
  fetch("/api/sudo-log")
    .then((r) => r.json())
    .then((list) => {
      const body = $("sudoBody");
      if (!body) return;
      if (!Array.isArray(list) || !list.length) {
        body.innerHTML = '<tr><td colspan="6" class="muted">没有记录</td></tr>';
        return;
      }
      body.innerHTML = list
        .map(
          (e) =>
            "<tr><td>" + esc(e.time) + "</td><td>" + esc(e.user) + "</td><td>" + esc(e.tty || "-") +
            "</td><td>" + esc(e.pwd || "-") + "</td><td>" + esc(e.target || "-") +
            '</td><td class="cmd-cell">' + esc(e.command || "-") + "</td></tr>"
        )
        .join("");
      const c = $("sudoCount");
      if (c) c.textContent = list.length + " 条";
    })
    .catch(() => {});
}


/* ---------- 第四阶段：服务探测 ---------- */
function loadProbes() {
  fetch("/api/probes", { cache: "no-store" })
    .then((r) => r.json())
    .then((list) => {
      if (!Array.isArray(list)) return;
      const grid = $("probeGrid");
      const sum = $("probeSummary");
      if (!grid || !sum) return;
      let ok = 0, down = 0, fail = 0;
      const seen = new Set();
      list.forEach((p) => {
        const t = p.target || {};
        const id = String(t.id || t.target || "");
        if (seen.has(id)) return;
        seen.add(id);
        let cls = "ok";
        if (p.status === "down") { cls = "down"; down++; }
        else if (p.status === "up-fail") { cls = "fail"; fail++; }
        else if (p.status === "pending") { cls = "pending"; }
        if (p.ok) ok++;
        const lat = p.ok ? Math.round(p.latency) + " ms" : (p.detail || "失败");
        const detail = (p.fails > 0 ? "失败 " + p.fails + " 次" : "正常") + " · " + (p.last || "");

        let card = null;
        for (let i = 0; i < grid.children.length; i++) {
          if (grid.children[i].dataset.pid === id) { card = grid.children[i]; break; }
        }
        if (!card) {
          card = document.createElement("div");
          card.className = "probe-card " + cls;
          card.dataset.pid = id;
          card.innerHTML = '<div class="probe-top"><span class="dot"></span><b></b><span class="probe-kind"></span></div>' +
            '<div class="probe-target"></div>' +
            '<div class="probe-foot"><span class="lat"></span><span class="detail"></span></div>';
          card.querySelector("b").textContent = t.name || id;
          card.querySelector(".probe-kind").textContent = t.kind || "";
          card.querySelector(".probe-target").textContent = t.target || "";
          grid.appendChild(card);
        } else if (card.className !== "probe-card " + cls) {
          card.className = "probe-card " + cls;
        }
        const latEl = card.querySelector(".lat");
        const detEl = card.querySelector(".detail");
        if (latEl && latEl.textContent !== lat) latEl.textContent = lat;
        if (detEl && detEl.textContent !== detail) detEl.textContent = detail;
      });
      Array.prototype.slice.call(grid.children).forEach((c) => {
        if (!seen.has(c.dataset.pid)) c.remove();
      });
      const summaryHtml =
        '<div class="kv"><span>目标总数</span><b>' + list.length + "</b></div>" +
        '<div class="kv"><span>正常</span><b class="badge-on">' + ok + "</b></div>" +
        '<div class="kv"><span>失败中</span><b style="color:#fbbf24">' + fail + "</b></div>" +
        '<div class="kv"><span>异常</span><b class="badge-off">' + down + "</b></div>";
      if (sum.innerHTML !== summaryHtml) sum.innerHTML = summaryHtml;
    })
    .catch(() => {});
  loadProbeTrend();
}

function loadProbeTrend() {
  fetch("/api/probe-history?range=1h", { cache: "no-store" })
    .then((r) => r.json())
    .then((series) => {
      const el = document.getElementById("probeTrendChart");
      if (!el || !window.echarts || !Array.isArray(series) || !series.length) return;
      const byT = {};
      series.forEach((s) => {
        (s.points || []).forEach((p) => {
          const t = p.t;
          if (!byT[t]) byT[t] = { rate: 0, lat: 0, n: 0 };
          byT[t].rate += p.rate;
          byT[t].lat += p.lat;
          byT[t].n += 1;
        });
      });
      const times = Object.keys(byT).map(Number).sort((x, y) => x - y);
      const rateData = times.map((t) => [t * 1000, +(byT[t].rate / byT[t].n).toFixed(1)]);
      const latData = times.map((t) => [t * 1000, +(byT[t].lat / byT[t].n).toFixed(1)]);
      let chart = echarts.getInstanceByDom(el);
      if (!chart) chart = echarts.init(el);
      chart.setOption(
        {
          animationDuration: 300,
          tooltip: { trigger: "axis" },
          legend: { data: ["平均成功率 %", "平均延迟 ms"] },
          grid: { left: 55, right: 55, top: 40, bottom: 40 },
          xAxis: { type: "time" },
          yAxis: [
            { type: "value", name: "成功率 %", min: 0, max: 100 },
            { type: "value", name: "延迟 ms" },
          ],
          series: [
            { name: "平均成功率 %", type: "line", smooth: true, showSymbol: false, data: rateData, areaStyle: { opacity: 0.15 } },
            { name: "平均延迟 ms", type: "line", smooth: true, showSymbol: false, yAxisIndex: 1, data: latData },
          ],
        },
        true
      );
    })
    .catch(() => {});
}


/* ---------- 第五阶段：历史页（ECharts） ---------- */
const histCharts = {};
let histRange = "1h";

function histChart(id) {
  if (!window.echarts) return null;
  if (!histCharts[id]) {
    const el = $(id);
    if (!el) return null;
    histCharts[id] = echarts.init(el, null, { renderer: "canvas" });
  }
  return histCharts[id];
}

function histBaseOption(series, yFormatter) {
  return {
    backgroundColor: "transparent",
    tooltip: { trigger: "axis", backgroundColor: "rgba(8,20,34,0.92)", borderColor: "rgba(125,211,252,0.3)", textStyle: { color: "#d9ecfa" } },
    legend: { textStyle: { color: "#9fc3e0" }, top: 2 },
    grid: { left: 52, right: 18, top: 32, bottom: 52 },
    xAxis: { type: "time", axisLine: { lineStyle: { color: "rgba(125,211,252,0.25)" } }, axisLabel: { color: "#7c9cb5" }, splitLine: { show: false } },
    yAxis: { type: "value", axisLine: { show: false }, axisLabel: { color: "#7c9cb5", formatter: yFormatter }, splitLine: { lineStyle: { color: "rgba(125,211,252,0.1)" } } },
    dataZoom: [{ type: "inside" }, { type: "slider", height: 18, bottom: 8, borderColor: "rgba(125,211,252,0.2)", textStyle: { color: "#7c9cb5" }, fillerColor: "rgba(125,211,252,0.12)" }],
    series: series,
  };
}

function histLine(name, data, color, area) {
  return {
    name: name, type: "line", showSymbol: false, smooth: true,
    data: data,
    lineStyle: { width: 1.6, color: color },
    itemStyle: { color: color },
    areaStyle: area ? { color: { type: "linear", x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: color + "55" }, { offset: 1, color: color + "05" }] } } : undefined,
  };
}

function setHistOption(id, series, yFormatter) {
  const c = histChart(id);
  if (!c) return;
  c.setOption(histBaseOption(series, yFormatter), true);
}

function loadHistory() {
  if (!window.echarts) return;

  // 绑定 range 按钮（一次）
  if (!window.__histBound) {
    window.__histBound = true;
    document.querySelectorAll("#histRange button").forEach((btn) => {
      btn.addEventListener("click", () => {
        document.querySelectorAll("#histRange button").forEach((b) => b.classList.remove("active"));
        btn.classList.add("active");
        histRange = btn.dataset.range || "1h";
        loadHistory();
      });
    });
  }

  const tk = (p) => [p.t * 1000, p.cpu];

  fetch("/api/history?range=" + histRange, { cache: "no-store" })
    .then((r) => r.json())
    .then((list) => {
      if (!Array.isArray(list)) return;
      const t = (p) => p.t * 1000;
      setHistOption("histChart1", [
        histLine("CPU", list.map((p) => [t(p), p.cpu]), "#7dd3fc", true),
        histLine("内存", list.map((p) => [t(p), p.mem]), "#a78bfa", true),
        histLine("磁盘", list.map((p) => [t(p), p.disk]), "#34d399", false),
      ], "{value}%");
      setHistOption("histChart2", [
        histLine("负载 1", list.map((p) => [t(p), p.load1]), "#7dd3fc", false),
        histLine("负载 5", list.map((p) => [t(p), p.load5]), "#fbbf24", false),
        histLine("负载 15", list.map((p) => [t(p), p.load15]), "#f87171", false),
      ], "{value}");
      setHistOption("histChart3", [
        histLine("温度", list.map((p) => [t(p), p.temp]), "#f87171", true),
      ], "{value}°C");
      setHistOption("histChart4", [
        histLine("下载", list.map((p) => [t(p), p.rx]), "#7dd3fc", true),
        histLine("上传", list.map((p) => [t(p), p.tx]), "#a78bfa", true),
      ], (v) => (v >= 1048576 ? (v / 1048576).toFixed(1) + " MB/s" : (v / 1024).toFixed(0) + " KB/s"));
    })
    .catch(() => {});

  fetch("/api/probe-history?range=" + histRange, { cache: "no-store" })
    .then((r) => r.json())
    .then((series) => {
      if (!Array.isArray(series)) return;
      const colors = ["#7dd3fc", "#a78bfa", "#34d399", "#fbbf24", "#f87171", "#f472b6", "#60a5fa", "#c084fc",
        "#4ade80", "#fb923c", "#e879f9", "#2dd4bf", "#93c5fd", "#facc15", "#fda4af", "#86efac", "#c7d2fe"];
      const lines = series.map((s, i) =>
        histLine(s.name || s.id, (s.points || []).map((p) => [p.t * 1000, p.rate]), colors[i % colors.length], false)
      );
      setHistOption("histProbeChart", lines, "{value}%");
    })
    .catch(() => {});
}

window.addEventListener("resize", () => {
  Object.keys(histCharts).forEach((k) => histCharts[k] && histCharts[k].resize());
});


/* ---------- MySQL 页 ---------- */
function loadMySQL() {
  fetch("/api/mysql", { cache: "no-store" })
    .then((r) => r.json())
    .then((m) => {
      const sum = $("mysqlSummary");
      const body = $("mysqlTablesBody");
      if (!sum || !body) return;
      if (!m.ok) {
        sum.innerHTML = '<span class="muted">MySQL 不可用：' + esc(m.error || "") + "</span>";
        body.innerHTML = "";
        return;
      }
      sum.innerHTML =
        '<div class="kv"><span>版本</span><b>' + esc(m.version) + "</b></div>" +
        '<div class="kv"><span>连接数</span><b>' + m.connected + "</b></div>" +
        '<div class="kv"><span>运行时间</span><b>' + fmtUptime(m.uptime) + "</b></div>" +
        '<div class="kv"><span>执行语句</span><b>' + (m.questions || 0) + "</b></div>" +
        '<div class="kv"><span>数据大小</span><b>' + fmtBytes(m.dbSize) + "</b></div>";
      const rows = (m.tables || []).map(
        (t) =>
          "<tr><td>" + esc(t.name) + "</td><td>" + t.rows + "</td><td>" + fmtBytes(t.dataSize) +
          "</td><td>" + fmtBytes(t.indexSize) + "</td><td>" + esc(t.engine || "") + "</td></tr>"
      );
      body.innerHTML = rows.length ? rows.join("") : '<tr><td colspan="5" class="muted">无数据表</td></tr>';
    })
    .catch(() => {});
}


/* ---------- cron 表达式 → 中文 ---------- */
function cronHuman(expr) {
  const e = String(expr == null ? "" : expr).trim();
  const aliases = {
    "@yearly": "每年 1 月 1 日 00:00", "@annually": "每年 1 月 1 日 00:00",
    "@monthly": "每月 1 日 00:00", "@weekly": "每周日 00:00",
    "@daily": "每天 00:00", "@midnight": "每天 00:00",
    "@hourly": "每小时整点", "@reboot": "开机时",
  };
  if (aliases[e]) return aliases[e];
  const p = e.split(/\s+/);
  if (p.length < 5) return "";
  const mi = p[0], ho = p[1], dom = p[2], mon = p[3], dow = p[4];
  const pad = (n) => String(n).padStart(2, "0");
  const all = (x) => x === "*";
  const stepOf = (x) => (/^\*\/\d+$/.test(x) ? parseInt(x.slice(2), 10) : 0);
  const nums = (x) => (/^[\d,]+$/.test(x) ? x.split(",").map(Number) : null);
  const DOW = ["周日", "周一", "周二", "周三", "周四", "周五", "周六"];
  const MON = ["1 月", "2 月", "3 月", "4 月", "5 月", "6 月", "7 月", "8 月", "9 月", "10 月", "11 月", "12 月"];

  const timePart = () => {
    const ms = nums(mi), hs = nums(ho);
    if (ms && hs) {
      const out = [];
      hs.forEach((h) => ms.forEach((m) => out.push(pad(h) + ":" + pad(m))));
      return out.join("、");
    }
    if (stepOf(mi) > 0 && all(ho)) return "每 " + stepOf(mi) + " 分钟";
    if (stepOf(ho) > 0 && /^\d+$/.test(mi)) return "每 " + stepOf(ho) + " 小时（第 " + (+mi) + " 分）";
    if (all(mi) && all(ho)) return "每分钟";
    return "";
  };

  // 每天
  if (all(dom) && all(mon) && all(dow)) {
    const t = timePart();
    if (!t) return "";
    if (t === "每分钟") return "每分钟";
    if (t.indexOf("每 ") === 0 && t.indexOf(":") === -1) return t;
    return "每天 " + t;
  }
  // 每周
  if (all(dom) && all(mon) && !all(dow)) {
    const t = timePart();
    if (!t) return "";
    let d = "";
    if (/^\d+-\d+$/.test(dow)) {
      const parts = dow.split("-").map(Number);
      d = DOW[parts[0]] + "至" + DOW[parts[1]];
    } else {
      const ns = nums(dow);
      d = ns ? ns.map((n) => DOW[n] || ("周" + n)).join("、") : ("周" + dow);
    }
    return "每" + d + " " + t;
  }
  // 每月
  if (!all(dom) && all(mon) && all(dow)) {
    const t = timePart();
    if (!t) return "";
    const ns = nums(dom);
    const d = ns ? ns.join("、") + " 日" : dom + " 日";
    return "每月 " + d + " " + t;
  }
  return "";
}

/* ---------- 定时任务页 ---------- */
function loadTimers() {
  fetch("/api/timers")
    .then((r) => r.json())
    .then((d) => {
      const tb = $("timersBody");
      const cb = $("cronBody");
      if (!tb || !cb) return;
      const ts = Array.isArray(d.timers) ? d.timers : [];
      tb.innerHTML = ts.length
        ? ts.map((t) => '<tr><td>' + esc(t.unit) + '</td><td class="muted">' + esc(t.activates) + '</td><td>' + esc(t.next) + '</td><td>' + esc(t.left) + '</td><td>' + esc(t.last) + '</td><td class="muted">' + esc(t.passed) + '</td></tr>').join("")
        : '<tr><td colspan="6" class="muted">无</td></tr>';
      const c = $("timersCount");
      if (c) c.textContent = ts.length;
      const cs = Array.isArray(d.crons) ? d.crons : [];
      cb.innerHTML = cs.length
        ? cs.map((c2) => {
            const human = cronHuman(c2.schedule);
            const plan = human
              ? '<div>' + esc(human) + '</div><code class="cron-raw">' + esc(c2.schedule) + '</code>'
              : '<code>' + esc(c2.schedule) + '</code>';
            return '<tr><td>' + esc(c2.file) + '</td><td>' + plan + '</td><td>' + esc(c2.user) + '</td><td class="cmd-cell">' + esc(c2.command) + '</td></tr>';
          }).join("")
        : '<tr><td colspan="4" class="muted">无</td></tr>';
    })
    .catch(() => {});
}

// ---- 卡片点击水纹（v3）----
(function cardRippleInit() {
  if (window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
  document.addEventListener("click", function (e) {
    const card = e.target.closest(".card.clickable");
    if (!card) return;
    const r = card.getBoundingClientRect();
    const s = document.createElement("span");
    s.className = "ripple";
    s.style.left = e.clientX - r.left - 45 + "px";
    s.style.top = e.clientY - r.top - 45 + "px";
    card.appendChild(s);
    setTimeout(function () { s.remove(); }, 700);
  });
})();


/* ---------- P0：健康总览 / 阈值着色 / sparkline（2026-11-24） ---------- */
const HEALTH_RULES = { diskWarn: 85, diskBad: 95, tempWarn: 65, tempBad: 80, cpuWarn: 80, cpuBad: 90 };

function healthLevel(v, warn, bad) {
  if (v === null || v === undefined || !isFinite(v)) return "muted";
  if (v >= bad) return "bad";
  if (v >= warn) return "warn";
  return "ok";
}

function healthPill(name, level, value) {
  return '<span class="hb-pill ' + level + '"><i class="hb-dot"></i><b>' + name + '</b><span class="hb-val">' + value + "</span></span>";
}

function probeCounts() {
  if (!state.probes) return null;
  const seen = {};
  state.probes.forEach(function (p) {
    const t = p.target || {};
    const id = String(t.id || t.target || p.name || "");
    if (!seen[id]) seen[id] = p;
  });
  const list = Object.keys(seen).map(function (k) { return seen[k]; });
  const down = list.filter(function (p) { return p.status === "down"; }).length;
  const fail = list.filter(function (p) { return p.status === "up-fail"; }).length;
  return { total: list.length, down: down, fail: fail, ok: list.length - down - fail };
}

function applyHealth(st) {
  st = st || state.lastStats;
  if (!st) return;
  const pct = function (v) { return (v === null || v === undefined || !isFinite(v)) ? "--" : v.toFixed(0) + "%"; };
  const bads = [], warns = [], pills = [];

  // 容器（本机没有 Docker 时跳过该 pill）
  const dockerOK = !state.cfg || !state.cfg.capabilities || state.cfg.capabilities.docker !== false;
  if (dockerOK) {
    const dock = st.docker || { containers: [] };
    const stopped = (dock.containers || []).filter(function (c) { return c.state !== "running"; }).length;
    if (stopped > 0) {
      warns.push("容器 " + stopped + " 个非运行");
      pills.push(healthPill("容器", "warn", (dock.running || 0) + "/" + (dock.total || 0)));
    } else {
      pills.push(healthPill("容器", "ok", (dock.running || 0) + "/" + (dock.total || 0)));
    }
  }

  // 磁盘
  const disks = st.disk || [];
  const maxDisk = disks.length ? Math.max.apply(null, disks.map(function (d) { return d.percent || 0; })) : null;
  const diskLevel = healthLevel(maxDisk, HEALTH_RULES.diskWarn, HEALTH_RULES.diskBad);
  if (diskLevel === "bad") bads.push("磁盘 " + pct(maxDisk));
  else if (diskLevel === "warn") warns.push("磁盘 " + pct(maxDisk));
  pills.push(healthPill("磁盘", diskLevel, pct(maxDisk)));

  // 温度
  const temp = (st.temp && st.temp.temp > 0) ? st.temp.temp : null;
  const tempLevel = healthLevel(temp, HEALTH_RULES.tempWarn, HEALTH_RULES.tempBad);
  if (tempLevel === "bad") bads.push("温度 " + temp.toFixed(0) + "°C");
  else if (tempLevel === "warn") warns.push("温度 " + temp.toFixed(0) + "°C");
  pills.push(healthPill("温度", tempLevel, temp === null ? "无传感器" : temp.toFixed(0) + "°C"));

  // 采样缓冲（未登录时 sparkline 的数据源）
  const nowMs = Date.now();
  if (!state.lastSparkPush || nowMs - state.lastSparkPush > 2500) {
    state.lastSparkPush = nowMs;
    state.sparkBuf.push({ cpu: st.cpu.percent || 0, mem: st.mem.percent || 0, disk: maxDisk || 0, temp: temp || 0 });
    if (state.sparkBuf.length > 180) state.sparkBuf.shift();
  }

  // CPU 数字着色
  const cp = $("cpuPct");
  if (cp) {
    const p = st.cpu.percent;
    cp.style.color = p >= HEALTH_RULES.cpuBad ? "var(--bad)" : p >= HEALTH_RULES.cpuWarn ? "var(--warn)" : "";
  }

  // 服务（需登录）
  if (state.services) pills.push(healthPill("服务", "ok", state.services.length + " 个运行中"));
  else pills.push(healthPill("服务", "muted", "需登录"));

  // 探测（需登录）
  const pc = probeCounts();
  if (pc) {
    const lv = pc.down > 0 ? "bad" : pc.fail > 0 ? "warn" : "ok";
    if (pc.down > 0) bads.push("探测 " + pc.down + " 个异常");
    else if (pc.fail > 0) warns.push("探测 " + pc.fail + " 个失败");
    pills.push(healthPill("探测", lv, pc.ok + "/" + pc.total + " 正常"));
  } else {
    pills.push(healthPill("探测", "muted", "需登录"));
  }

  const box = $("hbPills");
  if (box) {
    const html = pills.join("");
    if (box.dataset.sig !== html) { box.innerHTML = html; box.dataset.sig = html; }
  }

  const note = $("hbNote");
  if (!note) return;
  let text, cls;
  if (bads.length) {
    text = "⚠ " + bads.concat(warns).join(" · ");
    cls = "hb-note bad";
  } else if (warns.length) {
    text = "· " + warns.join(" · ");
    cls = "hb-note warn";
  } else {
    text = "一切正常 · 已稳定运行 " + fmtUptime(st.uptime);
    cls = "hb-note ok";
  }
  if (note.textContent !== text) note.textContent = text;
  if (note.className !== cls) note.className = cls;
}

function loadHealthExtra() {
  if (!isLoggedIn()) {
    state.services = null;
    state.probes = null;
    applyHealth();
    return;
  }
  fetch("/api/services").then(function (r) { return r.json(); }).then(function (d) {
    state.services = Array.isArray(d) ? d : null;
    applyHealth();
  }).catch(function () {});
  fetch("/api/probes").then(function (r) { return r.json(); }).then(function (d) {
    state.probes = Array.isArray(d) ? d : null;
    applyHealth();
  }).catch(function () {});
}

const SPARK_H = 30;
function drawSpark(id, values, stroke, fill) {
  const canvas = $(id);
  if (!canvas || !values || values.length < 2) return;
  const dpr = window.devicePixelRatio || 1;
  const w = canvas.clientWidth || 220;
  const h = SPARK_H;
  if (canvas.width !== Math.round(w * dpr) || canvas.height !== Math.round(h * dpr)) {
    canvas.width = Math.round(w * dpr);
    canvas.height = Math.round(h * dpr);
  }
  const ctx = canvas.getContext("2d");
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.clearRect(0, 0, w, h);
  const min = Math.min.apply(null, values);
  const max = Math.max.apply(null, values);
  const span = Math.max(1, max - min);
  const pad = 3, n = values.length;
  const step = (w - pad * 2) / Math.max(1, n - 1);
  const yOf = function (v) { return h - pad - ((v - min) / span) * (h - pad * 2); };
  ctx.beginPath();
  values.forEach(function (v, i) {
    const x = pad + i * step, y = yOf(v);
    if (i === 0) ctx.moveTo(x, y); else ctx.lineTo(x, y);
  });
  ctx.strokeStyle = stroke;
  ctx.lineWidth = 1.4;
  ctx.lineJoin = "round";
  ctx.stroke();
  ctx.lineTo(pad + (n - 1) * step, h);
  ctx.lineTo(pad, h);
  ctx.closePath();
  const g = ctx.createLinearGradient(0, 0, 0, h);
  g.addColorStop(0, fill);
  g.addColorStop(1, "rgba(0,0,0,0)");
  ctx.fillStyle = g;
  ctx.fill();
}

function paintSparks() {
  let s = state.spark;
  if (!s && state.sparkBuf.length >= 2) {
    s = {
      cpu: state.sparkBuf.map(function (p) { return p.cpu; }),
      mem: state.sparkBuf.map(function (p) { return p.mem; }),
      disk: state.sparkBuf.map(function (p) { return p.disk; }),
      temp: state.sparkBuf.map(function (p) { return p.temp; }),
    };
  }
  if (!s) return;
  drawSpark("cpuSpark", s.cpu, "rgba(125,211,252,0.95)", "rgba(125,211,252,0.20)");
  drawSpark("memSpark", s.mem, "rgba(167,139,250,0.95)", "rgba(167,139,250,0.20)");
  drawSpark("diskSpark", s.disk, "rgba(52,211,153,0.95)", "rgba(52,211,153,0.20)");
  drawSpark("tempSpark", s.temp, "rgba(251,113,133,0.95)", "rgba(251,113,133,0.20)");
}

function loadSparks() {
  if (!isLoggedIn()) { state.spark = null; paintSparks(); return; }
  fetch("/api/history?range=1h", { cache: "no-store" })
    .then(function (r) { return r.json(); })
    .then(function (list) {
      if (!Array.isArray(list) || !list.length) return;
      const tail = list.slice(-180);
      state.spark = {
        cpu: tail.map(function (p) { return Number(p.cpu) || 0; }),
        mem: tail.map(function (p) { return Number(p.mem) || 0; }),
        disk: tail.map(function (p) { return Number(p.disk) || 0; }),
        temp: tail.map(function (p) { return Number(p.temp) || 0; }),
      };
      paintSparks();
    })
    .catch(function () {});
}


/* ---------- P2：登录空状态 / 刷新分级 / 事件时间线（2026-11-24） ---------- */
function showAuthGate(page) {
  const gate = $("authGate");
  if (!gate) return;
  gate.hidden = false;
  PAGES.forEach(function (p) { const v = $("view-" + p); if (v) v.hidden = true; });
  document.querySelectorAll(".nav-item").forEach(function (a) {
    a.classList.toggle("active", a.dataset.page === page);
  });
  closeSidebar();
}

function hideAuthGate() {
  const g = $("authGate");
  if (g) g.hidden = true;
}

/* 刷新频率分级：按当前页决定下一次拉取间隔 */
const REFRESH_MS = {
  overview: 2000, system: 2000, network: 2000,
  welcome: 5000, docker: 4000, services: 5000,
  probes: 3000, mysql: 5000, history: 5000, timers: 5000,
};
let statsTimer = null;

function scheduleStats() {
  if (statsTimer) { clearTimeout(statsTimer); statsTimer = null; }
  const page = currentPage();
  const ms = (REFRESH_MS[page] || 5000) * (state.lowBW ? 3 : 1);
  statsTimer = setTimeout(function () {
    fetchStats().then(function () {
      if (currentPage() === "probes") loadProbes();
      scheduleStats();
    }).catch(function () { scheduleStats(); });
  }, ms);
}

/* 事件时间线：从历史采样与探测历史推导异常段 */
function buildEvents(hist, probes) {
  const events = [];
  const rules = [
    { key: "cpu", limit: 90, title: "CPU 高负载" },
    { key: "mem", limit: 90, title: "内存占用高" },
    { key: "temp", limit: 80, title: "温度过高" },
  ];
  if (Array.isArray(hist)) {
    rules.forEach(function (rule) {
      let start = null, peak = 0, lastT = 0;
      const flush = function () {
        if (start !== null) {
          const dur = Math.max(1, Math.round((lastT - start) / 60));
          events.push({ t: start, kind: "warn", title: rule.title, detail: "峰值 " + peak.toFixed(0) + "% · 持续约 " + dur + " 分钟" });
        }
        start = null; peak = 0;
      };
      hist.forEach(function (p) {
        const v = Number(p[rule.key]) || 0;
        const t = Number(p.t) || 0;
        if (v >= rule.limit) {
          if (start === null) start = t;
          peak = Math.max(peak, v);
          lastT = t;
        } else if (start !== null) {
          flush();
        }
      });
      flush();
    });
  }
  if (Array.isArray(probes)) {
    probes.forEach(function (s) {
      const name = s.name || s.id || "探测";
      let start = null, minRate = 100, lastT = 0;
      const flush = function () {
        if (start !== null) {
          const dur = Math.max(1, Math.round((lastT - start) / 60));
          events.push({ t: start, kind: minRate < 1 ? "bad" : "warn", title: "探测异常 · " + name, detail: "成功率 " + minRate.toFixed(0) + "% · 持续约 " + dur + " 分钟" });
        }
        start = null; minRate = 100;
      };
      (s.points || []).forEach(function (p) {
        const rate = Number(p.rate);
        const t = Number(p.t) || 0;
        if (isFinite(rate) && rate < 99.5) {
          if (start === null) start = t;
          minRate = Math.min(minRate, rate);
          lastT = t;
        } else if (start !== null) {
          flush();
        }
      });
      flush();
    });
  }
  events.sort(function (a, b) { return b.t - a.t; });
  return events.slice(0, 12);
}

function renderEvents(list) {
  const box = $("eventList");
  if (!box) return;
  let html;
  if (!list || !list.length) {
    html = '<div class="ev-empty">最近 24 小时没有异常事件 🎉</div>';
  } else {
    html = list.map(function (e) {
      const d = new Date(e.t * 1000);
      const hh = String(d.getHours()).padStart(2, "0");
      const mm = String(d.getMinutes()).padStart(2, "0");
      const date = (d.getMonth() + 1) + "/" + d.getDate();
      return '<div class="ev-item ev-' + e.kind + '"><span class="ev-dot"></span><div class="ev-body">' +
        '<div class="ev-title">' + e.title + '</div>' +
        '<div class="ev-meta">' + date + " " + hh + ":" + mm + " · " + e.detail + "</div></div></div>";
    }).join("");
  }
  if (box.dataset.sig !== html) { box.innerHTML = html; box.dataset.sig = html; }
}

function loadEvents() {
  if (!isLoggedIn()) { renderEvents([]); return; }
  Promise.all([
    fetch("/api/history?range=24h", { cache: "no-store" }).then(function (r) { return r.json(); }).catch(function () { return []; }),
    fetch("/api/probe-history?range=24h", { cache: "no-store" }).then(function (r) { return r.json(); }).catch(function () { return []; }),
  ]).then(function (res) {
    renderEvents(buildEvents(res[0], res[1]));
  }).catch(function () {});
}


/* ---------- 存储详情 ---------- */
const STORAGE_COLORS = {
  "图片": "#7dd3fc", "视频": "#a78bfa", "音频": "#34d399", "文档": "#fbbf24",
  "代码/配置": "#60a5fa", "ISO 镜像": "#f472b6", "压缩包": "#fb7185",
  "安装包/程序": "#c084fc", "其他": "#94a3b8", "无扩展名": "#64748b",
};

async function loadStorage() {
  const sum = $("storageSummary");
  if (sum) sum.innerHTML = '<span class="muted">扫描中…（首次约几秒）</span>';
  try {
    const r = await fetch("/api/storage");
    const d = await r.json();
    renderStorage(d);
  } catch (e) {
    if (sum) sum.innerHTML = '<span class="muted">加载失败：' + (e && e.message ? e.message : e) + '</span>';
  }
}

function renderStorage(d) {
  if (!d || !d.categories) {
    const sum = $("storageSummary");
    if (sum) sum.innerHTML = '<span class="muted">' + (d && d.error ? d.error : "暂无数据") + '</span>';
    return;
  }
  const sum = $("storageSummary");
  if (sum) {
    sum.innerHTML = '<div class="kv"><span class="muted">总占用</span><b>' + fmtBytes(d.totalBytes) + '</b></div>' +
      '<div class="kv"><span class="muted">文件数</span><b>' + d.files + '</b></div>' +
      '<div class="kv"><span class="muted">最后扫描</span><b>' + ((d.scannedAt || "").slice(11, 19) || "—") + '</b></div>' +
      '<div class="kv"><span class="muted">耗时</span><b>' + d.elapsedSec + 's</b></div>';
  }
  const bars = $("storageBars");
  if (bars) {
    bars.innerHTML = d.categories.map(function (c) {
      const color = STORAGE_COLORS[c.name] || "#64748b";
      return '<div class="sb-row"><span class="sb-name">' + c.name + '</span>' +
        '<div class="sb-track"><div class="sb-fill" style="width:' + Math.max(0.6, c.pct) + '%;background:' + color + '"></div></div>' +
        '<span class="sb-val">' + fmtBytes(c.bytes) + '<i>' + c.pct + '%</i></span></div>';
    }).join("");
  }
  const dirs = $("storageDirs");
  if (dirs) {
    dirs.innerHTML = (d.topDirs || []).map(function (x) {
      return '<tr><td>' + x.name + '</td><td>' + fmtBytes(x.bytes) + '</td><td>' + (x.bytes / (d.totalBytes || 1) * 100).toFixed(1) + '%</td></tr>';
    }).join("");
  }
  const files = $("storageFiles");
  if (files) {
    files.innerHTML = (d.largestFiles || []).map(function (x) {
      return '<tr><td class="mono small">' + x.path + '</td><td>' + fmtBytes(x.bytes) + '</td></tr>';
    }).join("");
  }
  const tips = $("storageTips");
  if (tips) {
    tips.innerHTML = (d.suggestions || []).map(function (s) { return '<li>' + s + '</li>'; }).join("") || '<li>存储结构健康，暂时没有建议。</li>';
  }
}
