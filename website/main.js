// Sable website — no dependencies, no build step.
(() => {
  const root = document.documentElement;
  const reduceMotion = matchMedia("(prefers-reduced-motion: reduce)").matches;

  /* ───────── Theme: light / dark / system ───────── */
  const switches = document.querySelectorAll("[data-theme-switch]");
  const currentTheme = () => root.dataset.theme || "system";
  const syncSwitches = () => {
    const v = currentTheme();
    switches.forEach((group) =>
      group.querySelectorAll("button").forEach((b) => {
        const selected = b.dataset.value === v;
        b.setAttribute("aria-checked", String(selected));
        b.tabIndex = selected ? 0 : -1;
      })
    );
  };
  const setTheme = (v) => {
    if (v === "light" || v === "dark") root.dataset.theme = v;
    else delete root.dataset.theme;
    try { v === "system" ? localStorage.removeItem("sable-theme") : localStorage.setItem("sable-theme", v); } catch (_) {}
    syncSwitches();
  };
  switches.forEach((group) => {
    group.addEventListener("click", (e) => {
      const b = e.target.closest("button[data-value]");
      if (b) setTheme(b.dataset.value);
    });
    group.addEventListener("keydown", (e) => {
      if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
      const opts = [...group.querySelectorAll("button")];
      const i = opts.findIndex((b) => b.getAttribute("aria-checked") === "true");
      const next = opts[(i + (e.key === "ArrowRight" ? 1 : opts.length - 1)) % opts.length];
      setTheme(next.dataset.value);
      next.focus();
      e.preventDefault();
    });
  });
  syncSwitches();

  /* ───────── Scroll: nav state, hero parallax, window tilt ───────── */
  const nav = document.getElementById("nav");
  const win = document.getElementById("demo");
  let ticking = false;
  const onScroll = () => {
    ticking = false;
    const y = window.scrollY;
    nav.classList.toggle("scrolled", y > 8);
    if (reduceMotion) return;
    root.style.setProperty("--scroll", Math.min(y, 1600).toFixed(0));
    const r = win.getBoundingClientRect();
    const vh = window.innerHeight;
    // 0 when the window top sits at the bottom of the viewport, 1 once it reaches ~35% from the top.
    const p = Math.min(1, Math.max(0, (vh - r.top) / (vh * 0.65)));
    win.style.setProperty("--tilt", `${(1 - p) * 16}deg`);
    win.style.setProperty("--lift", (0.94 + p * 0.06).toFixed(3));
  };
  window.addEventListener("scroll", () => { if (!ticking) { ticking = true; requestAnimationFrame(onScroll); } }, { passive: true });
  window.addEventListener("resize", onScroll);
  onScroll();

  /* ───────── Reveal on view ───────── */
  const io = new IntersectionObserver((entries) => {
    entries.forEach((en) => {
      if (!en.isIntersecting) return;
      en.target.classList.add("in");
      io.unobserve(en.target);
    });
  }, { rootMargin: "0px 0px -8% 0px", threshold: 0.08 });
  document.querySelectorAll(".reveal").forEach((el, i) => {
    el.style.transitionDelay = `${Math.min(i % 4, 3) * 70}ms`;
    io.observe(el);
  });

  /* ───────── Card cursor glow ───────── */
  document.querySelectorAll("[data-glow]").forEach((card) => {
    card.addEventListener("pointermove", (e) => {
      const r = card.getBoundingClientRect();
      card.style.setProperty("--mx", `${e.clientX - r.left}px`);
      card.style.setProperty("--my", `${e.clientY - r.top}px`);
    });
  });

  /* ───────── Demo window ───────── */
  const thread = document.getElementById("thread");
  const form = document.getElementById("composer");
  const input = document.getElementById("composer-input");
  const sessionStatus = document.querySelector(".side-sessions li.on em");
  const sleep = (ms) => new Promise((r) => setTimeout(r, reduceMotion ? 0 : ms));
  let runId = 0;

  document.querySelector("[data-toggle-rail]").addEventListener("click", (e) => {
    const rail = win.dataset.rail !== "true";
    win.dataset.rail = String(rail);
    e.currentTarget.setAttribute("aria-label", rail ? "展开侧栏" : "收起侧栏");
  });

  const el = (tag, cls, html) => {
    const n = document.createElement(tag);
    if (cls) n.className = cls;
    if (html != null) n.innerHTML = html;
    return n;
  };
  const scrollDown = () => thread.scrollTo({ top: thread.scrollHeight, behavior: reduceMotion ? "auto" : "smooth" });
  const push = (node) => { thread.appendChild(node); scrollDown(); return node; };

  const userMsg = (text) => { const n = el("div", "msg user"); n.textContent = text; return push(n); };

  const aiMsg = async (text, id) => {
    const n = push(el("div", "msg ai", '<i class="av av-whale"></i><div class="text"><span class="thinking"><i></i><i></i><i></i></span></div>'));
    const body = n.querySelector(".text");
    await sleep(700);
    if (id !== runId) return;
    body.textContent = "";
    body.classList.add("caret");
    if (reduceMotion) { body.textContent = text; }
    else {
      for (let i = 0; i < text.length; i += 2) {
        if (id !== runId) return;
        body.textContent = text.slice(0, i + 2);
        if (i % 12 === 0) scrollDown();
        await sleep(22);
      }
    }
    body.classList.remove("caret");
    scrollDown();
  };

  const ICONS = {
    read: '<svg viewBox="0 0 24 24"><path d="M7 3.5h7l4 4V20a.5.5 0 0 1-.5.5h-10A.5.5 0 0 1 7 20z"/><path d="M14 3.5v4h4"/></svg>',
    run: '<svg viewBox="0 0 24 24"><path d="m5 8 4 4-4 4M12 16h7"/></svg>',
    ok: '<svg class="ok" viewBox="0 0 24 24"><path d="M5 12.5 10 17.5 19 7" stroke-width="2.6"/></svg>',
  };
  const tool = async (icon, label, target, ms, id) => {
    const n = push(el("div", "tool", `${ICONS[icon]}<span>${label} <code>${target}</code></span><span class="st"><i class="spin"></i></span>`));
    await sleep(ms);
    if (id !== runId) return;
    n.querySelector(".st").innerHTML = ICONS.ok;
  };

  const changes = () => push(el("div", "changes", `
    <header>修改了 4 个文件<span class="n"><span class="add">+42</span> <span class="del">−17</span></span></header>
    <ul>
      <li><span>internal/theme/tokens.go</span><b class="add">+9</b><b class="del">−5</b></li>
      <li><span>internal/app/ui_sidebar.go</span><b class="add">+21</b><b class="del">−8</b></li>
      <li><span>internal/chat/chat_navigation.go</span><b class="add">+10</b><b class="del">−3</b></li>
      <li><span>docs/design-tokens.md</span><b class="add">+2</b><b class="del">−1</b></li>
    </ul>`));

  const showReplay = () => {
    const replay = push(el("button", "replay", "↻ 重播演示"));
    replay.type = "button";
    replay.addEventListener("click", script);
  };

  const script = async () => {
    const id = ++runId;
    thread.innerHTML = "";
    if (sessionStatus) sessionStatus.textContent = "运行中 · 统一设计方案";
    await sleep(500);
    if (id !== runId) return;
    userMsg("侧栏展开时太宽，收起后又不好看，从统一设计的角度调整一下。");
    await sleep(600);
    if (id !== runId) return;
    await tool("read", "读取", "internal/theme/tokens.go", 900, id);
    if (id !== runId) return;
    await tool("read", "读取", "internal/app/ui_sidebar.go", 800, id);
    if (id !== runId) return;
    await aiMsg("展开宽度从 232 收到 224，拖拽范围限制在 200–288；收起后改成 56 宽的单列图标轨，所有按钮统一为 36 方格，和展开态一一对应。", id);
    if (id !== runId) return;
    await sleep(300);
    if (id !== runId) return;
    changes();
    await sleep(500);
    if (id !== runId) return;
    await tool("run", "运行", "go test ./internal/...", 1500, id);
    if (id !== runId) return;
    await aiMsg("测试全部通过。可以点左上角的按钮看看收起后的效果。", id);
    if (id !== runId) return;
    if (sessionStatus) sessionStatus.textContent = "已完成 · 4 个文件";
    showReplay();
  };

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    const text = input.value.trim();
    if (!text) return;
    const id = ++runId; // interrupts the scripted demo
    input.value = "";
    thread.querySelector(".replay")?.remove();
    thread.querySelector(".thinking")?.closest(".msg")?.remove();
    thread.querySelector(".caret")?.classList.remove("caret");
    const pending = thread.querySelector(".spin")?.parentElement;
    if (pending) {
      pending.textContent = "—";
      pending.setAttribute("aria-label", "已停止");
    }
    if (sessionStatus) sessionStatus.textContent = "回复中";
    userMsg(text);
    await aiMsg("这是网页上的演示，不会真的调用模型。下载 Sable、接上你自己的模型，它就能读代码、改文件、跑测试，或者帮你安排一支 Bot 团队。", id);
    if (id !== runId) return;
    if (sessionStatus) sessionStatus.textContent = "已回复";
    showReplay();
  });

  // Start the scripted conversation the first time the window is on screen.
  const demoIO = new IntersectionObserver((entries) => {
    if (entries.some((en) => en.isIntersecting)) { demoIO.disconnect(); if (runId === 0) script(); }
  }, { threshold: 0.35 });
  demoIO.observe(win);
})();
