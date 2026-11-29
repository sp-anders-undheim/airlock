/* Terminal workspace (UX §3.3): sidebar, editor groups (max 2, Q28), tabs = one attachment each, xterm.js over
   Airlock's own WebSocket endpoint. Layout is browser-local (localStorage); sessions live in the Core. */
'use strict';
(function () {
  const A = window.Airlock, h = A.h;
  const W = { groups: [{ id: 1, tabs: [], active: null }], focused: 0, dir: 'row', ratio: 0.5, collapsed: false, nextId: 2 };
  const tabs = new Map(); // session number -> Tab
  const enc = new TextEncoder();
  const browser = (() => { const ua = navigator.userAgent; return /Edg\//.test(ua) ? 'Edge' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : 'browser'; })();
  const side = A.$('#side'), main = A.$('#main'), wsEl = A.$('#ws');
  const session = (n) => (A.me ? A.me.sessions.find((s) => s.number === n) : null);
  const groupOf = (n) => W.groups.findIndex((g) => g.tabs.includes(n));
  const focusedGroup = () => W.groups[W.focused] || W.groups[0];
  const focusedTab = () => { const g = focusedGroup(); return g && g.active != null ? tabs.get(g.active) : null; };

  // ---------------------------------------------------------------- persistence (browser-local layout only)
  function save() {
    try {
      localStorage.setItem('airlock.ws.' + A.me.user.username, JSON.stringify({ groups: W.groups.map((g) => ({ tabs: g.tabs, active: g.active })),
        focused: W.focused, dir: W.dir, ratio: W.ratio, collapsed: W.collapsed }));
    } catch (e) {}
  }
  function restore() {
    try {
      const st = JSON.parse(localStorage.getItem('airlock.ws.' + A.me.user.username) || 'null');
      if (!st) return;
      W.dir = st.dir || 'row'; W.ratio = st.ratio || 0.5; W.collapsed = !!st.collapsed;
      W.groups = [];
      for (const g of st.groups || []) {
        const keep = (g.tabs || []).filter((n) => { const s = session(n); return s && s.state !== 'ended'; });
        if (keep.length || !W.groups.length) W.groups.push({ id: W.nextId++, tabs: keep, active: keep.includes(g.active) ? g.active : keep[0] ?? null });
      }
      if (!W.groups.length) W.groups.push({ id: W.nextId++, tabs: [], active: null });
      W.focused = Math.min(st.focused || 0, W.groups.length - 1);
      for (const g of W.groups) for (const n of g.tabs) tabs.set(n, newTab(n));
    } catch (e) {}
  }

  // ---------------------------------------------------------------- tabs
  function newTab(n) {
    const t = { n, status: 'idle', host: h('div', { class: 'tabpane', style: 'position:absolute;inset:0' }), term: null, fit: null, ws: null, card: null, poll: null, retries: 0, createdHere: false };
    t.termEl = h('div', { class: 'term' });
    t.host.appendChild(t.termEl);
    return t;
  }

  function ensureTerm(t) {
    if (t.term) return;
    t.term = new window.Terminal({ fontSize: (A.me && A.me.prefs.font_size) || 14, fontFamily: 'ui-monospace, "JetBrains Mono", "DejaVu Sans Mono", Menlo, monospace',
      cursorBlink: true, scrollback: 5000, theme: A.termTheme(), allowProposedApi: false });
    t.fit = new window.FitAddon.FitAddon();
    t.term.loadAddon(t.fit);
    t.term.open(t.termEl);
    t.term.attachCustomKeyEventHandler((e) => {
      const pk = A.me && A.me.prefs.palette_key === 'ctrl+shift+l' ? 'l' : ' ';
      return !(e.ctrlKey && e.shiftKey && (e.key.toLowerCase() === pk || (pk === ' ' && e.code === 'Space')));
    });
    t.term.onData((d) => { if (t.ws && t.ws.readyState === 1) t.ws.send(enc.encode(d)); });
    t.term.onBinary((d) => { if (t.ws && t.ws.readyState === 1) t.ws.send(Uint8Array.from(d, (c) => c.charCodeAt(0))); });
    t.term.onResize(({ cols, rows }) => { if (t.ws && t.ws.readyState === 1) t.ws.send(JSON.stringify({ type: 'resize', cols, rows })); });
    t.term.onSelectionChange(() => {
      if (localStorage.getItem('airlock.copyOnSelect') === '1' && t.term.hasSelection() && navigator.clipboard) navigator.clipboard.writeText(t.term.getSelection()).catch(() => {});
    });
    t.termEl.addEventListener('mousedown', () => focusTab(t.n));
    new ResizeObserver(() => fitTab(t)).observe(t.termEl);
  }
  function fitTab(t) { if (t.term && t.host.offsetParent !== null && t.termEl.clientWidth > 20) { try { t.fit.fit(); } catch (e) {} } }

  function setCard(t, card, dim) {
    if (t.card) t.card.remove();
    t.card = null;
    if (card) { t.card = h('div', { class: 'cardpane' + (dim ? ' dimmed' : '') }, card); t.host.appendChild(t.card); }
  }

  function connect(t) {
    const s = session(t.n);
    if (!s) { setCard(t, h('div', { class: 'paneCard errc' }, h('h3', {}, '#' + t.n + ' no longer exists'), h('div', { class: 'actions' }, h('button', { class: 'btn', on: { click: () => closeTab(t.n) } }, 'Close tab')))); return; }
    if (s.state === 'starting') return showStarting(t);
    if (s.state === 'ended') return showEnded(t, s);
    ensureTerm(t);
    if (t.ws) { t.intentional = true; t.ws.close(); }
    t.intentional = false;
    t.status = 'connecting';
    fitTab(t);
    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    const ws = new WebSocket(proto + '//' + location.host + '/ws/attach/' + t.n + '?cols=' + t.term.cols + '&rows=' + t.term.rows);
    ws.binaryType = 'arraybuffer';
    t.ws = ws;
    ws.onopen = () => {
      if (t.ws !== ws) return;
      t.status = 'attached';
      t.retries = 0;
      setCard(t, null);
      t.term.reset();
      t.term.write('\x1b[2m[airlock] ' + A.label(s) + ' · attached from web (' + browser + ') · ' + A.paletteKeyLabel() + ' commands\x1b[0m\r\n');
      ws.send(JSON.stringify({ type: 'resize', cols: t.term.cols, rows: t.term.rows }));
      if (isVisible(t)) t.term.focus();
      setTimeout(() => A.loadMe().catch(() => {}), 400);
      renderAll();
    };
    ws.onmessage = (ev) => {
      if (typeof ev.data !== 'string') { t.term.write(new Uint8Array(ev.data)); return; }
      let c;
      try { c = JSON.parse(ev.data); } catch (e) { return; }
      if (c.type === 'takeover') { t.status = 'takeover'; A.loadMe().then(() => showTakeover(t)).catch(() => showTakeover(t)); }
      else if (c.type === 'exit') { t.status = 'exit'; showExit(t); }
      else if (c.type === 'ended') { t.status = 'ended'; A.loadMe().then(() => showEnded(t, session(t.n))).catch(() => {}); }
      else if (c.type === 'error') { t.status = 'error'; showLost(t, c.text); }
    };
    ws.onclose = () => {
      if (t.ws !== ws) return;
      t.ws = null;
      if (t.intentional || ['takeover', 'exit', 'ended', 'error'].includes(t.status)) { renderAll(); return; }
      t.status = 'lost';
      if (t.retries < 6) { t.retries++; showLost(t, 'Reconnecting… (attempt ' + t.retries + ')', true); setTimeout(() => { if (t.status === 'lost' && tabs.get(t.n) === t) A.loadMe().then(() => connect(t)).catch(() => connect(t)); }, 1500 * t.retries); }
      else showLost(t, 'The connection to the session was lost.');
      renderAll();
    };
  }

  function showLost(t, text, auto) {
    setCard(t, h('div', { class: 'paneCard warnc' }, h('h3', {}, auto ? 'Connection lost' : 'Can\'t reach the session'), h('p', {}, text),
      h('p', { class: 'dim' }, 'The session keeps running on the server; only this browser tab lost its connection.'),
      h('div', { class: 'actions' }, h('button', { class: 'btn primary', on: { click: () => { t.retries = 0; connect(t); } } }, 'Reconnect'),
        h('button', { class: 'btn', on: { click: () => closeTab(t.n) } }, 'Close tab'))), true);
  }

  function showTakeover(t) {
    const s = session(t.n) || { number: t.n, ref: '?' };
    const where = s.attach_channel === 'ssh' ? 'over SSH' : s.attach_channel === 'web' ? 'in another browser tab' : 'elsewhere';
    const who = [s.attach_client ? s.attach_client.replace('SSH-2.0-', '') : null, s.attach_ip].filter(Boolean).join(', ');
    const others = (A.me ? A.me.sessions : []).filter((x) => x.state === 'running' && x.number !== t.n);
    setCard(t, h('div', { class: 'paneCard warnc' }, h('h3', {}, A.icon('swap'), ' Session taken over'),
      h('p', {}, A.label(s) + ' was opened ' + where + (s.attached_at ? ' at ' + A.time(s.attached_at) : '') + (who ? ' (' + who + ')' : '') + '.'),
      h('p', { class: 'dim' }, 'Only one terminal can be attached at a time, so this tab was disconnected. The session keeps running.'),
      h('div', { class: 'actions' }, h('button', { class: 'btn primary', on: { click: () => connect(t) } }, 'Take it back'),
        h('button', { class: 'btn', on: { click: () => closeTab(t.n) } }, 'Close tab'),
        others.length ? h('button', { class: 'btn link', on: { click: () => openSession(others[0].number) } }, 'Switch to #' + others[0].number) : null)), true);
    renderAll();
  }

  function showExit(t) {
    setCard(t, h('div', { class: 'paneCard' }, h('h3', {}, 'The shell exited'),
      h('p', { class: 'dim' }, 'The session keeps running (policy: ' + A.me.policy.text + '). Attach again for a new shell in the same container.'),
      h('div', { class: 'actions' }, h('button', { class: 'btn primary', on: { click: () => connect(t) } }, 'Start a new shell'),
        h('button', { class: 'btn', on: { click: () => closeTab(t.n) } }, 'Close tab'))), true);
    renderAll();
  }

  function showEnded(t, s) {
    if (!s) return connect(t);
    if (t.ws) { t.intentional = true; t.ws.close(); }
    t.status = 'ended';
    setCard(t, h('div', { class: 'paneCard warnc' }, h('h3', {}, A.label(s) + ' ended'),
      h('p', {}, 'Reason: ' + (s.ended_text || s.ended_reason) + (s.ended_at ? ' at ' + A.time(s.ended_at) : '') + '.'),
      h('p', { class: 'dim' }, 'Everything outside your home directory was reset. Recreate starts a fresh container from the same image.'),
      h('div', { class: 'actions' }, h('button', { class: 'btn primary', on: { click: async () => { if (s.notice) A.api('POST', '/sessions/' + s.number + '/seen').catch(() => {}); A.dismissToast('ended-' + s.number); const r = await A.relaunch(s, false); if (r) { await A.loadMe(); connect(t); } } } }, 'Recreate'),
        h('button', { class: 'btn', on: { click: async () => { if (await A.confirmRemove(s)) closeTab(t.n); } } }, 'Remove'),
        h('button', { class: 'btn link', on: { click: () => closeTab(t.n) } }, 'Close tab'))), true);
    renderAll();
  }

  const spin = ['⠋', '⠙', '⠹', '⠸', '⠼', '⠴', '⠦', '⠧', '⠇', '⠏'];
  function stepsList(steps, frame) {
    return h('ul', { class: 'steps' }, (steps || []).map((st) => {
      const icon = st.status === 'done' ? '✓' : st.status === 'running' ? spin[frame % spin.length] : st.status === 'failed' ? '✗' : '·';
      let right = st.status === 'done' ? 'done' : st.status === 'failed' ? 'FAILED' : '';
      let bar = null;
      if (st.status === 'running' && st.total > 0) { const p = Math.round((st.current / st.total) * 100); bar = h('span', { class: 'pbar' }, h('i', { style: 'width:' + p + '%' })); right = (st.current >> 20) + '/' + (st.total >> 20) + ' MB'; }
      return h('li', { class: st.status }, h('span', { class: 'si' }, icon), h('span', {}, st.name), h('span', { class: 'sr2' }, bar, right));
    }));
  }
  function progressPct(s) {
    const st = (s.steps || []).find((x) => x.status === 'running' && x.total > 0);
    return st ? Math.round((st.current / st.total) * 100) : null;
  }

  function showStarting(t) {
    t.status = 'starting';
    let frame = 0;
    const tick = async () => {
      if (tabs.get(t.n) !== t) return;
      let s;
      try { s = await A.api('GET', '/sessions/' + t.n); } catch (e) { t.poll = setTimeout(tick, 1500); return; }
      const me = A.me;
      const i = me.sessions.findIndex((x) => x.number === t.n);
      if (i >= 0) me.sessions[i] = s;
      if (s.state === 'running') { t.poll = null; await A.loadMe().catch(() => {}); connect(t); return; }
      if (s.state === 'ended') { t.poll = null; t.status = 'failed'; showFailed(t, s); renderAll(); return; }
      setCard(t, h('div', { class: 'paneCard' }, h('h3', {}, 'Starting ' + A.label(s)), stepsList(s.steps, frame++),
        h('p', { class: 'dim' }, 'You\'ll be attached as soon as it\'s ready.'),
        h('div', { class: 'actions' }, h('button', { class: 'btn link', on: { click: async () => { await A.api('POST', '/sessions/' + t.n + '/stop').catch(() => {}); if (t.createdHere) await A.api('POST', '/sessions/' + t.n + '/remove').catch(() => {}); closeTab(t.n); A.loadMe(); } } }, 'Cancel'))));
      renderStrips();
      t.poll = setTimeout(tick, 600);
    };
    if (t.poll) clearTimeout(t.poll);
    tick();
  }

  function showFailed(t, s) {
    setCard(t, h('div', { class: 'paneCard errc' }, h('h3', {}, 'Can\'t start ' + A.label(s)), stepsList(s.steps, 0),
      h('p', {}, s.error || 'The session failed to start.'), s.error_ref ? h('p', { class: 'dim' }, 'Reference: ' + s.error_ref) : null,
      h('div', { class: 'actions' }, h('button', { class: 'btn primary', on: { click: async () => { const r = await A.relaunch(s, false, true); if (r) showStarting(t); } } }, A.icon('restart'), ' Retry'),
        h('button', { class: 'btn', on: { click: async () => { const gi = groupOf(t.n); await A.api('POST', '/sessions/' + t.n + '/remove').catch(() => {}); closeTab(t.n); await A.loadMe(); openNewModal(Math.max(0, Math.min(gi, W.groups.length - 1))); } } }, 'Pick another image'),
        h('button', { class: 'btn link', on: { click: async () => { if (t.createdHere) await A.api('POST', '/sessions/' + t.n + '/remove').catch(() => {}); closeTab(t.n); A.loadMe(); } } }, 'Close tab'))));
  }

  // ---------------------------------------------------------------- opening / closing / moving tabs
  function openSession(n, gi) {
    const s = session(n);
    if (!s) return;
    if (s.state === 'ended' && !tabs.has(n)) {
      A.relaunch(s, false).then((r) => { if (r) openSession(n, gi); });
      return;
    }
    if (tabs.has(n)) {
      const g = groupOf(n);
      W.groups[g].active = n;
      W.focused = g;
      const t = tabs.get(n);
      if (['takeover', 'lost', 'exit', 'error'].includes(t.status)) connect(t);
      renderAll();
      focusTab(n);
      return;
    }
    const target = gi !== undefined && W.groups[gi] ? gi : W.focused;
    const t = newTab(n);
    tabs.set(n, t);
    W.groups[target].tabs.push(n);
    W.groups[target].active = n;
    W.focused = target;
    renderAll();
    connect(t);
    save();
  }
  A.openSession = openSession;

  function closeTab(n, keepGroup) {
    const t = tabs.get(n);
    if (!t) return;
    if (t.poll) clearTimeout(t.poll);
    if (t.ws) { t.intentional = true; t.ws.close(); }
    if (t.term) t.term.dispose();
    t.host.remove();
    tabs.delete(n);
    const gi = groupOf(n);
    if (gi >= 0) {
      const g = W.groups[gi];
      const idx = g.tabs.indexOf(n);
      g.tabs.splice(idx, 1);
      if (g.active === n) g.active = g.tabs[Math.min(idx, g.tabs.length - 1)] ?? null;
      if (!g.tabs.length && W.groups.length > 1 && !keepGroup) { W.groups.splice(gi, 1); W.focused = 0; }
    }
    renderAll();
    save();
    const ft = focusedTab();
    if (ft) focusTab(ft.n);
  }

  function closeGroup(gi) {
    for (const n of [...W.groups[gi].tabs]) closeTab(n, true);
    if (W.groups.length > 1) W.groups.splice(gi, 1);
    W.focused = 0;
    renderAll();
    save();
  }

  function moveTab(n, toGi, index) {
    const from = groupOf(n);
    if (from < 0) return;
    const fg = W.groups[from];
    fg.tabs.splice(fg.tabs.indexOf(n), 1);
    if (fg.active === n) fg.active = fg.tabs[0] ?? null;
    const tg = W.groups[toGi];
    if (index === undefined || index > tg.tabs.length) index = tg.tabs.length;
    tg.tabs.splice(index, 0, n);
    tg.active = n;
    W.focused = toGi;
    if (!fg.tabs.length && W.groups.length > 1) { W.groups.splice(from, 1); W.focused = W.groups.indexOf(tg); }
    renderAll();
    save();
    focusTab(n);
  }

  // Split moves the tab into a new group (one session = one attachment). Only tab in its group: new group gets a picker.
  function split(dir, n) {
    if (W.groups.length >= 2) return;
    W.dir = dir;
    const g = focusedGroup();
    n = n ?? g.active;
    const ng = { id: W.nextId++, tabs: [], active: null };
    W.groups.push(ng);
    if (n != null && g.tabs.length > 1) { moveTab(n, 1); return; }
    W.focused = 1;
    renderAll();
    save();
  }

  function focusTab(n) {
    const gi = groupOf(n);
    if (gi < 0) return;
    const changed = W.focused !== gi;
    W.focused = gi;
    W.groups[gi].active = n;
    if (changed) renderAll(); else { renderSide(); renderStrips(); }
    const t = tabs.get(n);
    if (t && t.term && t.status === 'attached') setTimeout(() => t.term.focus(), 0);
  }
  A.refocus = () => { const t = focusedTab(); if (t && t.term && t.status === 'attached') t.term.focus(); };
  const isVisible = (t) => { const gi = groupOf(t.n); return gi >= 0 && W.groups[gi].active === t.n; };

  // ---------------------------------------------------------------- rendering
  function tabLabel(n) {
    const s = session(n);
    const t = tabs.get(n);
    if (!s) return { dot: 'ended', text: '#' + n, name: '' };
    let dot = s.state === 'running' ? '' : s.state;
    if (t && (t.status === 'takeover' || t.status === 'lost')) dot = 'ended';
    return { dot, text: '#' + s.number + ' ' + s.ref, name: s.name, newer: !!s.newer_digest, ssh: t && t.status === 'takeover', pct: s.state === 'starting' ? progressPct(s) : null };
  }

  function renderStrips() {
    main.querySelectorAll('.group').forEach((gel) => {
      const gi = Number(gel.dataset.gi);
      const g = W.groups[gi];
      if (!g) return;
      const tabsEl = gel.querySelector('.tabs');
      A.clear(tabsEl);
      for (const n of g.tabs) tabsEl.appendChild(tabEl(n, gi));
      gel.className = 'group ' + (W.groups.length > 1 ? (gi === W.focused ? 'focused' : 'unfocused') : 'focused');
    });
  }

  function tabEl(n, gi) {
    const L = tabLabel(n);
    const g = W.groups[gi];
    const el = h('div', { class: 'tab' + (g.active === n ? ' active' : ''), draggable: 'true', title: '', dataset: { n: String(n) },
      on: { click: () => focusTab(n), contextmenu: (e) => { e.preventDefault(); tabMenu(n, e.clientX, e.clientY); },
        auxclick: (e) => { if (e.button === 1) closeTab(n); },
        dragstart: (e) => { e.dataTransfer.setData('text/airlock-tab', String(n)); e.dataTransfer.effectAllowed = 'move'; el.classList.add('dragging'); hideHover(); },
        dragend: () => { el.classList.remove('dragging'); clearDrop(); },
        mouseenter: () => scheduleHover(n, el), mouseleave: hideHover } },
    h('span', { class: 'dot ' + L.dot }), h('span', { class: 'tl' }, L.text), L.name ? h('span', { class: 'tn' }, L.name) : null,
    L.newer ? h('span', { class: 'mini', title: 'A newer image is available' }, '↑') : null,
    L.ssh ? h('span', { class: 'mini', title: 'Taken over' }, '⇄ SSH') : null,
    L.pct !== null && L.pct !== undefined ? h('span', { class: 'mini' }, L.pct + '%') : null,
    h('button', { class: 'tx', title: 'Detach (the session keeps running)', on: { click: (e) => { e.stopPropagation(); closeTab(n); } } }, '×'));
    return el;
  }

  function groupEl(g, gi) {
    const strip = h('div', { class: 'strip' }, h('div', { class: 'tabs' }),
      h('button', { class: 'plus', title: 'New session in this group (N)', on: { click: () => { W.focused = gi; openNewModal(gi); } } }, '+'),
      h('div', { class: 'gact' }, W.groups.length === 1 ? h('button', { title: 'Split right', on: { click: () => split('row') } }, A.icon('splitRight')) : null,
        h('button', { title: 'More actions', on: { click: (e) => groupMenu(gi, e.currentTarget) } }, A.icon('more')),
        W.groups.length > 1 ? h('button', { title: 'Close group (detaches its tabs)', on: { click: () => closeGroup(gi) } }, A.icon('x')) : null));
    const body = h('div', { class: 'pane-body' });
    const el = h('div', { class: 'group', dataset: { gi: String(gi) }, on: { mousedown: () => { if (W.focused !== gi) { W.focused = gi; renderSide(); renderStrips(); } } } }, strip, body);
    for (const n of g.tabs) {
      const t = tabs.get(n);
      t.host.style.display = g.active === n ? '' : 'none';
      body.appendChild(t.host);
    }
    if (!g.tabs.length) body.appendChild(W.groups.length > 1 ? groupPicker(gi) : emptyState());
    // drag & drop
    body.addEventListener('dragover', (e) => onDragOver(e, gi, body));
    body.addEventListener('dragleave', (e) => { if (!body.contains(e.relatedTarget)) clearDrop(); });
    body.addEventListener('drop', (e) => onDrop(e, gi));
    strip.addEventListener('dragover', (e) => onStripOver(e, gi, strip));
    strip.addEventListener('drop', (e) => onDrop(e, gi));
    return el;
  }

  function emptyState() {
    const me = A.me;
    const atLimit = me.limits.active >= me.limits.max_sessions;
    const running = me.sessions.filter((s) => s.state !== 'ended');
    return h('div', { class: 'empty' }, h('h2', {}, running.length ? 'No session open here' : 'No sessions yet'),
      h('p', {}, running.length ? 'Pick a session in the sidebar, or start a new one.' : 'A session is a disposable container from an approved image. Your home (~) is mounted in every session.'),
      h('button', { class: 'btn primary', disabled: atLimit, on: { click: () => openNewModal(W.focused) } }, A.icon('plus'), ' New session…'),
      h('p', { class: 'dim', style: 'margin-top:14px' }, 'Your favourite images are listed first in the picker.'),
      h('p', { class: 'dim' }, h('kbd', {}, A.paletteKeyLabel()), ' opens the command palette · same sessions over SSH: ', h('code', {}, me.ssh_hint)));
  }

  function groupPicker(gi) {
    const avail = A.me.sessions.filter((s) => s.state === 'running' && !tabs.has(s.number));
    return h('div', { class: 'empty' }, h('h2', {}, 'Open a session in this group'),
      avail.length ? h('div', { class: 'list', style: 'text-align:left' }, avail.map((s) => h('div', { class: 'srow', style: 'cursor:pointer', on: { click: () => openSession(s.number, gi) } },
        h('span', { class: 'dot' }), h('span', { class: 'num' }, '#' + s.number), h('span', { class: 'img mono' }, s.ref), h('span', { class: 'nm' }, s.name || ''), h('span', { class: 'st' }, 'Open ▸'))))
        : h('p', {}, 'All running sessions are already open.'),
      h('button', { class: 'btn primary', on: { click: () => openNewModal(gi) } }, A.icon('plus'), ' New session…'),
      h('button', { class: 'btn link', on: { click: () => closeGroup(gi) } }, 'Close group'));
  }

  function renderMain() {
    for (const t of tabs.values()) if (t.host.parentNode) t.host.parentNode.removeChild(t.host);
    A.clear(main);
    main.className = 'main' + (W.dir === 'col' ? ' col' : '');
    W.groups.forEach((g, gi) => {
      if (gi === 1) main.appendChild(sash());
      const el = groupEl(g, gi);
      if (W.groups.length > 1) el.style.flex = (gi === 0 ? W.ratio : 1 - W.ratio) + ' 1 0';
      main.appendChild(el);
    });
    renderStrips();
    requestAnimationFrame(() => { for (const t of tabs.values()) fitTab(t); });
  }

  function sash() {
    const el = h('div', { class: 'sash', title: 'Drag to resize' });
    el.addEventListener('mousedown', (e) => {
      e.preventDefault();
      el.classList.add('drag');
      const r = main.getBoundingClientRect();
      const move = (ev) => {
        W.ratio = Math.min(0.85, Math.max(0.15, W.dir === 'col' ? (ev.clientY - r.top) / r.height : (ev.clientX - r.left) / r.width));
        const gs = main.querySelectorAll('.group');
        gs[0].style.flex = W.ratio + ' 1 0';
        gs[1].style.flex = 1 - W.ratio + ' 1 0';
      };
      const up = () => { el.classList.remove('drag'); document.removeEventListener('mousemove', move); document.removeEventListener('mouseup', up); save(); for (const t of tabs.values()) fitTab(t); };
      document.addEventListener('mousemove', move);
      document.addEventListener('mouseup', up);
    });
    return el;
  }

  function renderSide() {
    const me = A.me;
    if (!me) return;
    A.clear(side);
    wsEl.classList.toggle('collapsed', W.collapsed);
    const atLimit = me.limits.active >= me.limits.max_sessions;
    side.append(h('div', { class: 'sh' }, h('span', { class: 'lbl' }, 'Sessions ' + me.limits.active + '/' + me.limits.max_sessions),
      h('button', { class: 'collapse', title: W.collapsed ? 'Expand sidebar' : 'Collapse sidebar', on: { click: toggleSidebar } }, A.icon(W.collapsed ? 'expand' : 'collapse'))));
    side.append(h('button', { class: 'newbtn', disabled: atLimit || me.home.full, title: atLimit ? 'Session limit reached (' + me.limits.active + '/' + me.limits.max_sessions + ')' : 'New session (N)', on: { click: () => openNewModal(W.focused) } },
      A.icon('plus'), h('span', {}, 'New session'), h('kbd', {}, 'N')));
    const ft = focusedTab();
    const list = h('div', { class: 'sessions' });
    for (const s of me.sessions) {
      const t = tabs.get(s.number);
      let l2;
      if (s.state === 'running') l2 = [s.name, t && t.status === 'attached' ? 'attached here' : s.attached ? 'attached (' + s.attach_channel + ')' : 'detached', A.ago(s.started_at)].filter(Boolean).join(' · ');
      else if (s.state === 'starting') l2 = 'starting…';
      else l2 = 'ended · ' + (s.ended_text || s.ended_reason);
      const badges = [];
      if (s.newer_digest) badges.push(h('span', { class: 'badge' }, 'newer image'));
      if (s.tag_deprecated) badges.push(h('span', { class: 'badge warn', title: 'Restart offers ' + (s.newest_tag || 'a newer tag') }, '! deprecated' + (s.tag_eol ? ' · EOL ' + s.tag_eol : '')));
      if (s.idle_ends_at && !s.attached && A.until(s.idle_ends_at) < Math.min(1800, me.policy.idle_timeout_sec * 0.8)) badges.push(h('span', { class: 'badge warn' }, '! ' + A.dur(Math.max(60, A.until(s.idle_ends_at))) + ' left'));
      list.appendChild(h('button', { class: 'sitem' + (ft && ft.n === s.number ? ' current' : ''), title: A.label(s), on: { click: () => (s.state === 'ended' ? A.relaunch(s, false).then((r) => r && openSession(s.number)) : openSession(s.number)) } },
        h('div', { class: 'l1' }, h('span', { class: 'num' }, '#' + s.number), h('b', {}, s.ref), h('span', { class: 'dot ' + (s.state === 'running' ? '' : s.state) })),
        h('div', { class: 'l2' }, l2), badges.length ? h('div', { class: 'l3' }, badges) : null));
    }
    if (!me.sessions.length) list.appendChild(h('div', { class: 'dim', style: 'padding:6px 10px;font-size:12px' }, 'No sessions yet.'));
    side.append(list);
    // session actions: only for a running, attached focused tab
    const fs = ft ? session(ft.n) : null;
    if (fs && fs.state === 'running' && ft.status === 'attached') {
      const pos = W.groups.length > 1 ? (W.dir === 'row' ? (W.focused ? 'right group' : 'left group') : (W.focused ? 'bottom group' : 'top group')) : null;
      const two = W.groups.length > 1;
      const pk = (me.prefs.prefix || 'C-g').replace('C-', 'Ctrl-');
      side.append(h('div', { class: 'actions' }, h('div', { class: 'cap' }, h('span', { class: 'dot' }), ' ', h('b', { class: 'mono' }, '#' + fs.number + ' ' + fs.ref), ' ', h('span', { class: 'dim' }, fs.name || ''), pos ? h('span', { class: 'dim' }, ' · ' + pos) : null),
        h('div', { class: 'row' },
          h('button', { class: 'ibtn', title: 'Detach: close this tab; the session keeps running. SSH: ' + pk + ' q', on: { click: () => closeTab(fs.number) } }, A.icon('detach')),
          h('button', { class: 'ibtn', title: 'Restart…: recreate the container; home is kept' + (fs.newer_digest ? '. A newer image is available.' : ''), on: { click: () => restartTab(fs) } }, A.icon('restart'), fs.newer_digest ? h('span', { class: 'up' }, '↑') : null),
          h('button', { class: 'ibtn stop', title: 'Stop…: end the session (the container is removed, home is kept)', on: { click: () => A.confirmStop(fs) } }, A.icon('stop')),
          h('span', { class: 'div' }),
          h('button', { class: 'ibtn', disabled: two, title: two ? 'Max 2 groups in v1: close a group first, or drag the tab to the other group' : 'Split right: move this tab into a new group on the right', on: { click: () => split('row') } }, A.icon('splitRight')),
          h('button', { class: 'ibtn', disabled: two, title: two ? 'Max 2 groups in v1: close a group first, or drag the tab to the other group' : 'Split down: move this tab into a new group below', on: { click: () => split('col') } }, A.icon('splitDown')))));
    }
    side.append(h('div', { class: 'nav' }, h('a', { href: '/', title: 'Home' }, A.icon('home'), h('span', {}, 'Home')),
      h('a', { href: '/catalogue', title: 'Image catalogue' }, A.icon('box'), h('span', {}, 'Image catalogue')),
      h('a', { href: '/help', title: 'Help & SSH access' }, A.icon('help'), h('span', {}, 'Help & SSH access'))));
  }

  function renderAll() { renderSide(); renderMain(); }

  function toggleSidebar() { W.collapsed = !W.collapsed; renderSide(); save(); requestAnimationFrame(() => { for (const t of tabs.values()) fitTab(t); }); }

  async function restartTab(s) {
    const t = tabs.get(s.number);
    let r;
    if (s.newer_digest || (s.tag_deprecated && s.newest_tag)) r = await A.relaunch(s, true); else r = await A.confirmRestart(s);
    if (r && t) { if (t.ws) { t.intentional = true; t.ws.close(); } showStarting(t); }
  }

  // ---------------------------------------------------------------- menus
  function tabMenu(n, x, y) {
    const s = session(n);
    const two = W.groups.length > 1;
    const running = s && s.state === 'running';
    A.menu(x, y, [
      { label: 'Detach', icon: 'detach', run: () => closeTab(n) },
      { label: 'Restart…', icon: 'restart', disabled: !running, run: () => restartTab(s) },
      { label: 'Stop…', icon: 'stop', disabled: !running, run: () => A.confirmStop(s) },
      { sep: true },
      { label: 'Split right', icon: 'splitRight', disabled: two, run: () => { focusTab(n); split('row', n); } },
      { label: 'Split down', icon: 'splitDown', disabled: two, run: () => { focusTab(n); split('col', n); } },
      { label: 'Move to other group', icon: 'swap', disabled: !two, run: () => moveTab(n, groupOf(n) === 0 ? 1 : 0) },
      { sep: true },
      { label: 'Rename…', icon: 'edit', disabled: !s, run: () => rename(s) },
    ]);
  }
  function groupMenu(gi, anchor) {
    const r = anchor.getBoundingClientRect();
    const g = W.groups[gi];
    const two = W.groups.length > 1;
    A.menu(r.right - 230, r.bottom + 2, [
      { label: 'New session in this group', icon: 'plus', run: () => openNewModal(gi) },
      { label: 'Split right', icon: 'splitRight', disabled: two, run: () => split('row') },
      { label: 'Split down', icon: 'splitDown', disabled: two, run: () => split('col') },
      { label: 'Detach all tabs in this group', icon: 'detach', disabled: !g.tabs.length, run: () => [...g.tabs].forEach((n) => closeTab(n, true)) },
      two ? { label: 'Close group', icon: 'x', run: () => closeGroup(gi) } : null,
    ], 230);
  }
  function rename(s) {
    const input = h('input', { type: 'text', value: s.name || '', maxLength: 32, style: 'width:100%' });
    const err = h('div', { class: 'error-line' });
    const go = async (close) => {
      try { await A.api('POST', '/sessions/' + s.number + '/rename', { name: input.value.trim() }); await A.loadMe(); close(); } catch (e) { err.textContent = A.errText(e); }
      return true;
    };
    const m = A.modal({ title: 'Rename #' + s.number + ' ' + s.ref, body: h('div', {}, h('label', { class: 'field' }, 'Name'), input, h('div', { class: 'dim', style: 'font-size:12px;margin-top:4px' }, 'letters, digits, - _ . (max 32). Empty removes the name.'), err),
      enter: () => go(m.close), buttons: [{ label: 'Cancel', link: true }, { label: 'Rename', primary: true, onClick: go }] });
  }

  // ---------------------------------------------------------------- hover card
  let hoverTimer = null, hoverEl = null;
  function scheduleHover(n, el) {
    clearTimeout(hoverTimer);
    hoverTimer = setTimeout(() => {
      const s = session(n);
      if (!s) return;
      hideHover();
      const r = el.getBoundingClientRect();
      const t = tabs.get(n);
      hoverEl = h('div', { class: 'hovercard', style: 'left:' + Math.min(r.left, innerWidth - 300) + 'px;top:' + (r.bottom + 6) + 'px' }, h('b', {}, A.label(s)),
        h('div', { class: 'kv' }, h('span', { class: 'dim' }, 'State'), h('span', {}, s.state + (t ? ' · ' + t.status : '') + (s.started_at ? ' · up ' + A.ago(s.started_at) : '')),
          h('span', { class: 'dim' }, 'Image'), h('span', { class: 'mono' }, s.repository + ':' + s.tag + (s.version ? ' = ' + s.version : '')),
          h('span', { class: 'dim' }, 'Digest'), h('span', { class: 'mono' }, A.short(s.digest) || '-'),
          h('span', { class: 'dim' }, 'Update'), h('span', { class: s.newer_digest ? 'warn' : '' }, s.newer_digest ? 'newer image available' + (s.newer_version ? ' (' + s.newer_version + ')' : '') + ': Restart to use it' : 'up to date'),
          s.tag_deprecated ? [h('span', { class: 'dim' }, 'Tag'), h('span', { class: 'warn' }, '! deprecated' + (s.tag_eol ? ' · EOL ' + s.tag_eol : '') + (s.newest_tag ? ': Restart offers ' + s.newest_tag : ''))] : null,
          h('span', { class: 'dim' }, 'Limits'), h('span', {}, s.cpus + ' CPU · ' + A.quota(s.memory_mib * 1048576) + ' RAM'),
          h('span', { class: 'dim' }, 'Home'), h('span', { class: 'mono' }, '/home/' + A.me.user.username)));
      document.body.appendChild(hoverEl);
    }, 650);
  }
  function hideHover() { clearTimeout(hoverTimer); if (hoverEl) { hoverEl.remove(); hoverEl = null; } }

  // ---------------------------------------------------------------- drag and drop
  let dropEl = null, dropTarget = null;
  function clearDrop() {
    if (dropEl) { dropEl.remove(); dropEl = null; }
    dropTarget = null;
    main.querySelectorAll('.insert-before').forEach((x) => x.classList.remove('insert-before'));
    main.querySelectorAll('.drop-end').forEach((x) => x.classList.remove('drop-end'));
  }
  const dragged = (e) => e.dataTransfer.types.includes('text/airlock-tab');
  function onDragOver(e, gi, body) {
    if (!dragged(e)) return;
    e.preventDefault();
    const r = body.getBoundingClientRect();
    clearDrop();
    if (W.groups.length === 1) {
      // edge halves: right half -> split right, bottom half -> split down
      const fx = (e.clientX - r.left) / r.width, fy = (e.clientY - r.top) / r.height;
      let zone = null;
      if (fx > 0.5 && fx - 0.5 >= fy - 0.5) zone = 'row'; else if (fy > 0.5) zone = 'col';
      if (!zone) return;
      dropTarget = { kind: 'split', dir: zone };
      dropEl = h('div', { class: 'dropzone', style: zone === 'row' ? 'left:50%;right:0;top:0;bottom:0' : 'left:0;right:0;top:50%;bottom:0' }, zone === 'row' ? 'Split right · opens in a new group' : 'Split down · opens in a new group');
      body.appendChild(dropEl);
    } else {
      dropTarget = { kind: 'move', gi };
      dropEl = h('div', { class: 'dropzone', style: 'inset:0' }, 'Move here');
      body.appendChild(dropEl);
    }
  }
  function onStripOver(e, gi, strip) {
    if (!dragged(e)) return;
    e.preventDefault();
    clearDrop();
    const tabEls = [...strip.querySelectorAll('.tab')];
    let index = tabEls.length;
    for (let i = 0; i < tabEls.length; i++) { const r = tabEls[i].getBoundingClientRect(); if (e.clientX < r.left + r.width / 2) { index = i; break; } }
    if (index < tabEls.length) tabEls[index].classList.add('insert-before'); else strip.classList.add('drop-end');
    dropTarget = { kind: 'move', gi, index };
  }
  function onDrop(e, gi) {
    if (!dragged(e)) return;
    e.preventDefault();
    const n = Number(e.dataTransfer.getData('text/airlock-tab'));
    const t = dropTarget;
    clearDrop();
    if (!t || !tabs.has(n)) return;
    if (t.kind === 'split') {
      if (W.groups[groupOf(n)].tabs.length < 2) { A.toast('dnd', { kind: 'info', title: 'Nothing to split', text: 'This is the only tab in its group. Open another session first, or use Split right to pick one.' }); setTimeout(() => A.dismissToast('dnd'), 4000); return; }
      W.dir = t.dir;
      W.groups.push({ id: W.nextId++, tabs: [], active: null });
      moveTab(n, 1);
    } else {
      const from = groupOf(n);
      let idx = t.index;
      if (from === t.gi && idx !== undefined && W.groups[from].tabs.indexOf(n) < idx) idx--;
      moveTab(n, t.gi, idx);
    }
  }

  // ---------------------------------------------------------------- new session modal (image -> tag -> name)
  async function openNewModal(gi) {
    const me = A.me;
    if (me.limits.active >= me.limits.max_sessions) { A.alert('Can\'t start a new session', 'You already have ' + me.limits.active + ' of ' + me.limits.max_sessions + ' sessions. Stop or remove one you don\'t need, or ask an admin to raise your limit.'); return; }
    if (me.home.full) { A.alert('Your home is full', 'Free up space in your home directory before starting a new session.'); return; }
    let cat;
    try { cat = await A.api('GET', '/catalogue'); } catch (e) { A.alert('Can\'t load the image catalogue', A.errText(e)); return; }
    const C = A.cat;
    const st = { img: null, tag: null, col: 0, filter: '', tool: '', all: false };
    const filterIn = h('input', { type: 'text', placeholder: 'Search images, tools…  /' });
    const toolSel = h('select', { 'aria-label': 'Tool filter', style: 'width:100%;margin-top:6px' }, h('option', { value: '' }, 'Tool: any'), C.allTools(cat).map((t) => h('option', { value: t }, 'Tool: ' + t)));
    const nameIn = h('input', { type: 'text', maxLength: 32, placeholder: 'optional', style: 'width:100%' });
    const imgCol = h('div', {}), tagCol = h('div', {}), detCol = h('div', {});
    const pf = h('div', { class: 'pf' }, filterIn, toolSel);
    const err = h('div', { class: 'error-line' });
    const crumbs = h('span', { class: 'crumbs' });
    const visible = () => cat.filter((c) => C.matches(c, st.filter, st.tool));
    const pickDefaultTag = (c) => { st.all = false; return (C.defaultTag(c) || {}).tag || null; };
    const selImg = () => cat.find((c) => c.name === st.img);
    const draw = () => {
      const vis = visible();
      if (!vis.find((c) => c.name === st.img)) { st.img = vis[0] ? vis[0].name : null; st.tag = vis[0] ? pickDefaultTag(vis[0]) : null; }
      // Keep the search box in the DOM so it keeps the focus while typing.
      while (imgCol.lastChild && imgCol.lastChild !== pf) imgCol.removeChild(imgCol.lastChild);
      if (pf.parentNode !== imgCol) imgCol.prepend(pf);
      const favs = vis.filter((c) => c.favourite), rest = vis.filter((c) => !c.favourite);
      const row = (c) => h('div', { class: 'pi' + (c.name === st.img ? ' active' : ''), on: { click: () => { st.img = c.name; st.tag = pickDefaultTag(c); st.col = 1; draw(); } } },
        h('button', { class: 'star' + (c.favourite ? ' on' : ''), title: c.favourite ? 'Remove from favourites' : 'Add to favourites', on: { click: async (e) => { e.stopPropagation(); try { await A.api(c.favourite ? 'DELETE' : 'PUT', '/favourites/' + encodeURIComponent(c.name)); c.favourite = !c.favourite; cat.sort((a, b) => b.favourite - a.favourite); draw(); A.loadMe(); } catch (er) { err.textContent = A.errText(er); } } } }, '★'),
        h('span', {}, c.name));
      if (favs.length) { imgCol.append(h('div', { class: 'ps' }, 'Favourites')); favs.forEach((c) => imgCol.append(row(c))); }
      imgCol.append(h('div', { class: 'ps' }, 'All approved images'));
      rest.forEach((c) => imgCol.append(row(c)));
      if (!vis.length) imgCol.append(h('div', { class: 'pi dim' }, 'No images match.'));
      const c = selImg();
      A.clear(tagCol);
      A.clear(detCol);
      if (!c) return;
      const n = C.counts(c), def = (C.defaultTag(c) || {}).tag;
      tagCol.append(h('div', { class: 'ps' }, 'Tags · ' + c.name + (n.total > C.NEWEST && !st.all ? ' · ' + C.NEWEST + ' newest' : '')));
      for (const t of C.visibleTags(c, st.all, st.tag)) {
        const info = t.end_of_life ? [h('span', {}, '✗ end of life')] : t.deprecated ? [h('span', { class: 'warn' }, '! deprecated' + (t.eol ? ' · EOL ' + t.eol : ''))]
          : [t.version && t.version !== t.tag ? '= ' + t.version : '', t.moving ? (t.version && t.version !== t.tag ? ' · ' : '') + 'moving' : t.published_at ? (t.version && t.version !== t.tag ? ' · ' : '') + A.since(t.published_at) : ''];
        const newer = C.newerThan(c, t);
        tagCol.append(h('div', { class: 'pi' + (t.tag === st.tag ? ' active' : '') + (t.end_of_life ? ' disabled' : ''), title: t.end_of_life ? 'End of life since ' + t.eol + ': not available for new sessions' : newer ? 'Newer than your session #' + newer.number : '',
          on: { click: () => { if (!t.end_of_life) { st.tag = t.tag; st.col = 2; draw(); } } } }, h('span', {}, t.tag, t.tag === def ? h('span', { class: 'tbadge', style: 'margin-left:6px' }, 'default') : null, newer ? h('span', { class: 'acc' }, ' ↑') : null), h('span', { class: 'pinfo' }, info)));
      }
      if (n.total > C.NEWEST) tagCol.append(h('button', { class: 'btn link showall', style: 'margin-left:6px', on: { click: () => { st.all = !st.all; draw(); } } }, st.all ? '▴ Show the ' + C.NEWEST + ' newest only' : '▾ ' + C.showAllLabel(c)));
      const tg = c.tags.find((t) => t.tag === st.tag) || {};
      detCol.append(h('div', {}, h('b', { class: 'mono' }, c.repository.replace(/^[^/]*[.:][^/]*\//, '') + ':' + (st.tag || '?')), tg.version ? h('span', { class: 'dim' }, ' = ' + tg.version + (tg.published_at ? ' · published ' + A.since(tg.published_at) : '')) : null),
        h('p', { style: 'margin:6px 0' }, c.description || ''), c.tools && c.tools.length ? h('div', { class: 'chips' }, c.tools.map((x) => h('span', {}, x))) : null,
        tg.deprecated ? h('p', { class: 'warn', style: 'font-size:13px' }, '! This tag is deprecated' + (tg.eol ? ' and reaches its end of life on ' + tg.eol : '') + '.') : null,
        h('p', { class: 'dim', style: 'font-size:13px' }, st.tag === 'latest' ? 'Moving tag: a restart can offer a newer version. Pin a number to stay put.' : 'Pinned tag: stays on this version.'),
        h('label', { class: 'field' }, 'Name (optional)'), nameIn,
        h('label', { class: 'field' }, 'Resources'), h('div', { style: 'font-size:13px' }, me.limits.cpus + ' CPU · ' + A.quota(me.limits.memory_mib * 1048576) + ' RAM · home /home/' + me.user.username), err);
      A.clear(crumbs).append(h(st.col === 0 ? 'b' : 'span', {}, '① Image'), '›', h(st.col === 1 ? 'b' : 'span', {}, '② Tag'), '›', h(st.col === 2 ? 'b' : 'span', {}, '③ Name'));
    };
    filterIn.addEventListener('input', () => { st.filter = filterIn.value.toLowerCase().trim(); draw(); });
    toolSel.addEventListener('change', () => { st.tool = toolSel.value; draw(); });
    const start = async (close) => {
      if (!st.img || !st.tag) return true;
      try {
        const s = await A.api('POST', '/sessions', { image: st.img, tag: st.tag, name: nameIn.value.trim() });
        close();
        await A.loadMe();
        const t = newTab(s.number);
        t.createdHere = true;
        tabs.set(s.number, t);
        const g = W.groups[gi] || focusedGroup();
        g.tabs.push(s.number);
        g.active = s.number;
        W.focused = W.groups.indexOf(g);
        renderAll();
        showStarting(t);
        save();
      } catch (e) { err.textContent = A.errText(e); }
      return true;
    };
    const sub = 'session ' + (me.limits.active + 1) + ' of ' + me.limits.max_sessions + (W.groups.length > 1 ? ' · opens in the ' + (gi === 0 ? (W.dir === 'row' ? 'left' : 'top') : (W.dir === 'row' ? 'right' : 'bottom')) + ' group' : ' · opens in the focused group');
    const m = A.modal({ title: 'New session', wide: true, head: h('span', { class: 'dim' }, sub), body: h('div', { class: 'picker', style: 'margin:-14px -16px' }, imgCol, tagCol, detCol),
      hint: '↑↓ move · ←→ column · Enter start · Esc cancel',
      buttons: [{ label: 'Cancel', link: true }, { label: 'Start session ⏎', primary: true, onClick: start }] });
    m.el.querySelector('.mh').insertBefore(crumbs, m.el.querySelector('.mh .x'));
    m.el.addEventListener('keydown', (e) => {
      if (e.target === nameIn && !['Enter', 'ArrowUp', 'ArrowDown'].includes(e.key)) return;
      if (e.target === toolSel) return;
      const c = selImg();
      const vis = visible();
      if (e.key === 'Enter') { e.preventDefault(); e.stopPropagation(); start(m.close); }
      else if (e.key === 'ArrowRight' && e.target !== filterIn) { st.col = Math.min(2, st.col + 1); if (st.col === 2) nameIn.focus(); draw(); e.preventDefault(); }
      else if (e.key === 'ArrowLeft' && e.target !== filterIn) { st.col = Math.max(0, st.col - 1); m.el.focus(); draw(); e.preventDefault(); }
      else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        const d = e.key === 'ArrowDown' ? 1 : -1;
        if (st.col === 0 || e.target === filterIn) {
          const order = [...vis.filter((x) => x.favourite), ...vis.filter((x) => !x.favourite)];
          const i = order.findIndex((x) => x.name === st.img);
          const nx = order[Math.min(order.length - 1, Math.max(0, i + d))];
          if (nx) { st.img = nx.name; st.tag = pickDefaultTag(nx); }
        } else if (c) {
          const ok = C.visibleTags(c, st.all, st.tag).filter((t) => !t.end_of_life);
          const i = ok.findIndex((t) => t.tag === st.tag);
          const nx = ok[Math.min(ok.length - 1, Math.max(0, i + d))];
          if (nx) st.tag = nx.tag;
        }
        draw();
      } else if (e.key === '/' && e.target !== filterIn) { e.preventDefault(); filterIn.focus(); }
    });
    m.el.tabIndex = -1;
    draw();
    setTimeout(() => m.el.focus(), 0);
  }
  A.newSession = () => openNewModal(W.focused);

  // ---------------------------------------------------------------- palette items, keys
  A.paletteItems = function () {
    const items = [];
    const ft = focusedTab();
    const fs = ft ? session(ft.n) : null;
    if (fs) {
      const sec = 'Focused tab · #' + fs.number;
      const two = W.groups.length > 1;
      items.push({ section: sec, icon: 'detach', label: 'Detach', run: () => closeTab(fs.number) });
      if (fs.state === 'running') {
        items.push({ section: sec, icon: 'restart', label: 'Restart…' + (fs.newer_digest ? ' (newer image available)' : ''), run: () => restartTab(fs) });
        items.push({ section: sec, icon: 'stop', label: 'Stop…', run: () => A.confirmStop(fs) });
      }
      if (!two) {
        items.push({ section: sec, icon: 'splitRight', label: 'Split right with…', run: () => split('row') });
        items.push({ section: sec, icon: 'splitDown', label: 'Split down with…', run: () => split('col') });
      } else {
        items.push({ section: sec, icon: 'swap', label: 'Move tab to other group', run: () => moveTab(fs.number, W.focused === 0 ? 1 : 0) });
        items.push({ section: sec, icon: 'terminal', label: 'Focus other group', run: () => { W.focused = W.focused === 0 ? 1 : 0; renderAll(); A.refocus(); } });
      }
      items.push({ section: sec, icon: 'edit', label: 'Rename…', run: () => rename(fs) });
    }
    items.push({ section: 'Airlock', icon: W.collapsed ? 'expand' : 'collapse', label: 'Toggle sidebar', run: toggleSidebar });
    return items;
  };
  A.letterKeys = { n: () => openNewModal(W.focused) };

  // ---------------------------------------------------------------- boot
  let first = true;
  A.onMe((me) => {
    if (first) {
      first = false;
      restore();
      const q = new URLSearchParams(location.search);
      history.replaceState(null, '', '/workspace');
      renderAll();
      for (const t of tabs.values()) connect(t);
      if (q.get('open')) openSession(Number(q.get('open')));
      if (q.get('new')) setTimeout(() => openNewModal(W.focused), 50);
      return;
    }
    // keep tab state in sync with the Core
    for (const t of tabs.values()) {
      const s = session(t.n);
      if (!s && t.status !== 'gone') {
        // Removed elsewhere (another window or SSH).
        t.status = 'gone';
        if (t.poll) clearTimeout(t.poll);
        setCard(t, h('div', { class: 'paneCard' }, h('h3', {}, '#' + t.n + ' was removed'), h('p', { class: 'dim' }, 'It was removed from another window or over SSH.'),
          h('div', { class: 'actions' }, h('button', { class: 'btn primary', on: { click: () => closeTab(t.n) } }, 'Close tab'))), true);
      } else if (s && s.state === 'ended' && t.status !== 'ended' && t.status !== 'failed') showEnded(t, s);
      else if (s && s.state !== 'ended' && (t.status === 'ended' || t.status === 'failed')) {
        // Recreated from another window or over SSH: offer to attach (attaching here would take over that terminal).
        t.status = 'idle';
        if (s.state === 'starting') showStarting(t);
        else setCard(t, h('div', { class: 'paneCard' }, h('h3', {}, A.label(s) + ' is running again'), h('p', { class: 'dim' }, 'It was recreated from another window or over SSH.'),
          h('div', { class: 'actions' }, h('button', { class: 'btn primary', on: { click: () => connect(t) } }, 'Attach'), h('button', { class: 'btn', on: { click: () => closeTab(t.n) } }, 'Close tab'))), true);
      }
      if (t.term && t.term.options.fontSize !== me.prefs.font_size) { t.term.options.fontSize = me.prefs.font_size; fitTab(t); }
    }
    renderSide();
    renderStrips();
  });
  window.addEventListener('resize', () => { for (const t of tabs.values()) fitTab(t); });
  A.boot({ poll: 4000 }).catch(() => {});
})();
