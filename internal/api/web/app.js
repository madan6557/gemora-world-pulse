(function () {
  "use strict";

  const state = {
    range: "24h",
    points: [],
    nextPulseMs: 0,
    clockSkewMs: 0,
    hoverIdx: -1,
    es: null,
  };

  const el = (id) => document.getElementById(id);
  const fmtIDR = (n) => "Rp " + Number(n || 0).toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  const fmtNum = (n) => Math.round(Number(n || 0)).toLocaleString("en-US");
  const fmtTime = (ms) => {
    const d = new Date(ms);
    return d.toLocaleString("en-GB", { month: "short", day: "2-digit", hour: "2-digit", minute: "2-digit" });
  };

  function setStreamState(cls, label) {
    const dot = el("streamDot");
    dot.className = "dot " + cls;
    el("streamLabel").textContent = label;
  }

  function renderRegion(containerId, r) {
    const box = el(containerId);
    if (!box || !r) return;
    box.innerHTML = [
      ["Population", fmtNum(r.population)],
      ["Weather", r.weather || "--"],
      ["Temp", Number(r.temp_c || 0).toFixed(1) + " C"],
      ["Food Security", (Number(r.food_security || 0) * 100).toFixed(1) + "%"],
      ["Sentiment", Number(r.sentiment || 0).toFixed(1)],
      ["Danger", "Level " + (r.danger_level || "--")],
    ].map(([k, v]) => `<div class="kv"><div class="k">${k}</div><div class="v">${v}</div></div>`).join("");
  }

  async function loadPulse() {
    const res = await fetch("/v1/public/pulse", { cache: "no-store" });
    if (!res.ok) throw new Error("HTTP " + res.status);
    const p = await res.json();
    el("worldLabel").textContent = p.world_id || "gemora-yar";
    el("idrRate").textContent = fmtIDR(p.idr_per_krm);
    el("idrRateMeta").textContent = Number(p.idr_per_krm || 0).toFixed(2);
    el("baseRate").textContent = fmtIDR(p.base_idr_per_krm);
    el("globalCPI").textContent = Number(p.global_cpi || 0).toFixed(2);
    const slotNum = Number(p.slot || 0) + 1;
    el("slotLabel").textContent = slotNum + "/52 · " + (p.slot_time || "00:00");
    el("civilClock").textContent = (p.date && p.date.formatted ? p.date.formatted : "--") + " · " + (p.slot_time || "00:00");

    el("statPop").textContent = fmtNum(p.total_population);
    el("statRoutes").textContent = (p.active_routes ?? "--") + " / " + (p.total_routes ?? "--");
    el("statStorms").textContent = String(p.storm_count ?? 0);
    el("statSentiment").textContent = Number(p.avg_sentiment || 0).toFixed(1);

    if (p.core_region) {
      el("coreName").textContent = p.core_region.name;
      renderRegion("coreStats", p.core_region);
    }
    if (p.frontline_region) {
      el("frontName").textContent = p.frontline_region.name;
      renderRegion("frontStats", p.frontline_region);
    }

    const tbody = el("factionRows");
    tbody.innerHTML = (p.factions || []).map((f) => {
      const status = f.at_war ? `<span class="badge badge-red">War</span>` : `<span class="badge">Peace</span>`;
      return `<tr><td>${escapeHtml(f.name)}</td><td class="num">${Number(f.local_cpi || 0).toFixed(2)}</td><td class="num">${Number(f.effective_idr_per_krm || 0).toFixed(2)}</td><td class="num">${status}</td></tr>`;
    }).join("");

    const list = el("bulletinList");
    const items = p.recent_bulletins || [];
    if (!items.length) {
      list.innerHTML = `<li class="muted">No recent public dispatches.</li>`;
    } else {
      list.innerHTML = items.map((ev) => (
        `<li><div class="b-meta">${escapeHtml(ev.date || "")} · ${escapeHtml(ev.kind || "")}</div><div>${escapeHtml(ev.message || "")}</div></li>`
      )).join("");
    }

    if (p.server_ms) state.clockSkewMs = p.server_ms - Date.now();
    if (p.next_pulse_ms) state.nextPulseMs = p.next_pulse_ms;
  }

  async function loadIntraday(range) {
    state.range = range;
    const res = await fetch("/v1/public/currency/intraday?range=" + encodeURIComponent(range), { cache: "no-store" });
    if (!res.ok) throw new Error("HTTP " + res.status);
    const data = await res.json();
    state.points = Array.isArray(data.points) ? data.points : [];
    state.hoverIdx = -1;

    const delta = Number(data.change_pct || 0);
    const deltaEl = el("rangeDelta");
    deltaEl.textContent = (delta >= 0 ? "+" : "") + delta.toFixed(2) + "% (" + range.toUpperCase() + ")";
    deltaEl.className = "delta " + (delta > 0 ? "up" : delta < 0 ? "down" : "");
    el("winHigh").textContent = fmtIDR(data.high_idr);
    el("winLow").textContent = fmtIDR(data.low_idr);
    el("winCount").textContent = String(data.count || state.points.length);
    drawChart();
  }

  function escapeHtml(s) {
    return String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
  }

  function drawChart() {
    const canvas = el("krmChart");
    if (!canvas) return;
    const rect = canvas.getBoundingClientRect();
    const dpr = window.devicePixelRatio || 1;
    const w = Math.max(100, Math.floor(rect.width));
    const h = Math.max(100, Math.floor(rect.height));
    canvas.width = w * dpr;
    canvas.height = h * dpr;
    const ctx = canvas.getContext("2d");
    ctx.scale(dpr, dpr);

    ctx.clearRect(0, 0, w, h);
    const pts = state.points;
    if (!pts.length) {
      ctx.fillStyle = "#9e908a";
      ctx.font = "12px Inter, sans-serif";
      ctx.fillText("Waiting for first data point", 16, h / 2);
      return;
    }

    const padL = 62, padR = 14, padT = 16, padB = 26;
    const plotW = w - padL - padR;
    const plotH = h - padT - padB;

    let minV = Infinity, maxV = -Infinity;
    for (const p of pts) {
      if (p.idr_per_krm < minV) minV = p.idr_per_krm;
      if (p.idr_per_krm > maxV) maxV = p.idr_per_krm;
    }
    if (minV === maxV) {
      minV -= 5;
      maxV += 5;
    } else {
      const margin = (maxV - minV) * 0.12;
      minV -= margin;
      maxV += margin;
    }

    const xOf = (i) => pts.length === 1 ? padL + plotW / 2 : padL + (i / (pts.length - 1)) * plotW;
    const yOf = (v) => padT + (1 - (v - minV) / (maxV - minV)) * plotH;

    // Horizontal grid
    ctx.strokeStyle = "rgba(58, 45, 45, 0.7)";
    ctx.lineWidth = 1;
    ctx.fillStyle = "#9e908a";
    ctx.font = "11px ui-monospace, SFMono-Regular, monospace";
    ctx.textAlign = "right";
    ctx.textBaseline = "middle";
    const ticks = 4;
    for (let i = 0; i <= ticks; i++) {
      const v = minV + ((maxV - minV) * i) / ticks;
      const y = yOf(v);
      ctx.beginPath();
      ctx.moveTo(padL, y);
      ctx.lineTo(w - padR, y);
      ctx.stroke();
      ctx.fillText(v.toFixed(1), padL - 8, y);
    }

    // Time labels
    ctx.textAlign = "center";
    ctx.textBaseline = "top";
    const labelCount = Math.min(4, pts.length);
    for (let i = 0; i < labelCount; i++) {
      const idx = labelCount === 1 ? 0 : Math.round((i / (labelCount - 1)) * (pts.length - 1));
      ctx.fillText(fmtTime(pts[idx].ts_ms), xOf(idx), h - padB + 8);
    }

    // Area fill
    ctx.beginPath();
    ctx.moveTo(xOf(0), yOf(pts[0].idr_per_krm));
    for (let i = 1; i < pts.length; i++) {
      ctx.lineTo(xOf(i), yOf(pts[i].idr_per_krm));
    }
    ctx.lineTo(xOf(pts.length - 1), padT + plotH);
    ctx.lineTo(xOf(0), padT + plotH);
    ctx.closePath();
    const grad = ctx.createLinearGradient(0, padT, 0, padT + plotH);
    grad.addColorStop(0, "rgba(239, 190, 66, 0.24)");
    grad.addColorStop(1, "rgba(239, 190, 66, 0.0)");
    ctx.fillStyle = grad;
    ctx.fill();

    // Line stroke
    ctx.beginPath();
    ctx.moveTo(xOf(0), yOf(pts[0].idr_per_krm));
    for (let i = 1; i < pts.length; i++) {
      ctx.lineTo(xOf(i), yOf(pts[i].idr_per_krm));
    }
    ctx.strokeStyle = "#efbe42";
    ctx.lineWidth = 2;
    ctx.stroke();

    // Hover crosshair
    if (state.hoverIdx >= 0 && state.hoverIdx < pts.length) {
      const p = pts[state.hoverIdx];
      const cx = xOf(state.hoverIdx);
      const cy = yOf(p.idr_per_krm);
      ctx.strokeStyle = "rgba(245, 239, 230, 0.35)";
      ctx.setLineDash([4, 4]);
      ctx.beginPath();
      ctx.moveTo(cx, padT);
      ctx.lineTo(cx, padT + plotH);
      ctx.stroke();
      ctx.setLineDash([]);
      ctx.fillStyle = "#efbe42";
      ctx.beginPath();
      ctx.arc(cx, cy, 4, 0, Math.PI * 2);
      ctx.fill();
    }
  }

  function bindChartHover() {
    const canvas = el("krmChart");
    const tip = el("chartTip");
    canvas.addEventListener("mousemove", (e) => {
      if (!state.points.length) return;
      const rect = canvas.getBoundingClientRect();
      const padL = 62, padR = 14;
      const plotW = Math.max(1, rect.width - padL - padR);
      const rel = (e.clientX - rect.left - padL) / plotW;
      const idx = Math.max(0, Math.min(state.points.length - 1, Math.round(rel * (state.points.length - 1))));
      state.hoverIdx = idx;
      const p = state.points[idx];
      tip.hidden = false;
      tip.textContent = fmtTime(p.ts_ms) + " · " + fmtIDR(p.idr_per_krm) + " · CPI " + Number(p.global_cpi || 0).toFixed(2) + " · Slot " + (Number(p.slot || 0) + 1);
      drawChart();
    });
    canvas.addEventListener("mouseleave", () => {
      state.hoverIdx = -1;
      tip.hidden = true;
      drawChart();
    });
  }

  function updateCountdown() {
    if (!state.nextPulseMs) return;
    const rem = Math.max(0, state.nextPulseMs - (Date.now() + state.clockSkewMs));
    const sec = Math.floor(rem / 1000);
    const mm = String(Math.floor(sec / 60)).padStart(2, "0");
    const ss = String(sec % 60).padStart(2, "0");
    el("countdown").textContent = "Next " + mm + ":" + ss;
  }

  function connectStream() {
    if (state.es) state.es.close();
    const es = new EventSource("/v1/public/stream");
    state.es = es;
    es.onopen = () => setStreamState("live", "SSE connected");
    es.addEventListener("tick", () => {
      loadPulse().catch(() => {});
      loadIntraday(state.range).catch(() => {});
    });
    es.addEventListener("shock", () => {
      loadPulse().catch(() => {});
    });
    es.onerror = () => setStreamState("err", "Reconnecting");
  }

  document.querySelectorAll(".range-btn").forEach((btn) => {
    btn.addEventListener("click", () => {
      document.querySelectorAll(".range-btn").forEach((b) => b.classList.remove("active"));
      btn.classList.add("active");
      loadIntraday(btn.dataset.range).catch(() => {});
    });
  });

  window.addEventListener("resize", drawChart);
  bindChartHover();
  Promise.all([loadPulse(), loadIntraday("24h")]).catch(() => setStreamState("err", "Unavailable"));
  connectStream();
  setInterval(updateCountdown, 1000);
  setInterval(() => {
    loadPulse().catch(() => {});
    loadIntraday(state.range).catch(() => {});
  }, 60000);
})();
