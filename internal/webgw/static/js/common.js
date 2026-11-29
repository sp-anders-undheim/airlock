/* Airlock web UI: shared helpers (vanilla JS, no framework, no build step). */
'use strict';
(function () {
  const A = (window.Airlock = {});

  // Let el.append(a, cond ? b : null) skip empty values like h() does (native append would print "null").
  const nativeAppend = Element.prototype.append;
  Element.prototype.append = function (...nodes) {
    return nativeAppend.apply(this, nodes.flat(Infinity).filter((n) => n !== null && n !== undefined && n !== false));
  };

  // ---------------------------------------------------------------- DOM
  A.h = function (tag, attrs, ...kids) {
    const el = document.createElement(tag);
    for (const [k, v] of Object.entries(attrs || {})) {
      if (v === undefined || v === null || v === false) continue;
      if (k === 'class') el.className = v;
      else if (k === 'text') el.textContent = v;
      else if (k === 'on') for (const [ev, fn] of Object.entries(v)) el.addEventListener(ev, fn);
      else if (k === 'style') el.style.cssText = v;
      else if (k === 'dataset') Object.assign(el.dataset, v);
      else if (k in el && typeof v !== 'string') el[k] = v;
      else el.setAttribute(k, v === true ? '' : v);
    }
    for (const c of kids.flat(Infinity)) {
      if (c === null || c === undefined || c === false) continue;
      el.appendChild(typeof c === 'string' || typeof c === 'number' ? document.createTextNode(String(c)) : c);
    }
    return el;
  };
  const h = A.h;
  A.$ = (sel, root) => (root || document).querySelector(sel);
  A.clear = (el) => { while (el.firstChild) el.removeChild(el.firstChild); return el; };

  // ---------------------------------------------------------------- icons (inline SVG, drawn for Airlock)
  const P = {
    logo: '<path d="M12 2.5 4 6v6c0 4.6 3.4 8.4 8 9.5 4.6-1.1 8-4.9 8-9.5V6z"/><path d="M9 11.5V10a3 3 0 0 1 6 0v1.5"/><rect x="8" y="11.5" width="8" height="6" rx="1"/>',
    search: '<circle cx="11" cy="11" r="6.5"/><path d="m20 20-4.2-4.2"/>',
    home: '<path d="M3.5 11 12 4l8.5 7"/><path d="M5.5 9.5V20h13V9.5"/><path d="M10 20v-5h4v5"/>',
    box: '<path d="M3.5 7.5 12 3l8.5 4.5v9L12 21l-8.5-4.5z"/><path d="M3.5 7.5 12 12l8.5-4.5M12 12v9"/>',
    help: '<circle cx="12" cy="12" r="9"/><path d="M9.5 9.5a2.5 2.5 0 1 1 3.3 2.4c-.5.2-.8.6-.8 1.1v.8"/><circle cx="12" cy="16.8" r=".6" class="fill"/>',
    gear: '<circle cx="12" cy="12" r="3"/><path d="M12 2.5v2.2M12 19.3v2.2M4.6 4.6l1.6 1.6M17.8 17.8l1.6 1.6M2.5 12h2.2M19.3 12h2.2M4.6 19.4l1.6-1.6M17.8 6.2l1.6-1.6"/>',
    user: '<circle cx="12" cy="8" r="3.8"/><path d="M4.5 20.5c.8-4 3.8-6 7.5-6s6.7 2 7.5 6"/>',
    users: '<circle cx="9" cy="8.5" r="3.3"/><path d="M2.8 19.5c.6-3.4 3-5.2 6.2-5.2s5.6 1.8 6.2 5.2"/><path d="M15.5 5.6a3.2 3.2 0 0 1 0 6M17.3 14.5c2.2.5 3.6 2.2 4 5"/>',
    logout: '<path d="M14 4H5.5v16H14"/><path d="M10 12h10M16.5 8.5 20 12l-3.5 3.5"/>',
    detach: '<path d="M6 15 12 8l6 7z"/><path d="M6 19h12"/>',
    restart: '<path d="M19.5 12a7.5 7.5 0 1 1-2.2-5.3"/><path d="M19.8 4.5v4.6h-4.6"/>',
    stop: '<rect x="6" y="6" width="12" height="12" rx="1.5" class="fill"/>',
    splitRight: '<rect x="3.5" y="4.5" width="17" height="15" rx="1.5"/><path d="M12 4.5v15"/>',
    splitDown: '<rect x="3.5" y="4.5" width="17" height="15" rx="1.5"/><path d="M3.5 12h17"/>',
    plus: '<path d="M12 5v14M5 12h14"/>',
    x: '<path d="M6 6l12 12M18 6 6 18"/>',
    collapse: '<rect x="3.5" y="4.5" width="17" height="15" rx="1.5"/><path d="M9 4.5v15M15.5 9.5 13 12l2.5 2.5"/>',
    expand: '<rect x="3.5" y="4.5" width="17" height="15" rx="1.5"/><path d="M9 4.5v15M13 9.5l2.5 2.5-2.5 2.5"/>',
    more: '<circle cx="6" cy="12" r="1.2" class="fill"/><circle cx="12" cy="12" r="1.2" class="fill"/><circle cx="18" cy="12" r="1.2" class="fill"/>',
    star: '<path d="m12 3.5 2.6 5.4 5.9.8-4.3 4.1 1 5.8L12 16.8l-5.2 2.8 1-5.8-4.3-4.1 5.9-.8z"/>',
    key: '<circle cx="8" cy="15" r="4"/><path d="m11 12 8.5-8.5M16 7l2.5 2.5M14 9l2 2"/>',
    terminal: '<rect x="3" y="4.5" width="18" height="15" rx="1.5"/><path d="m7 9.5 3 2.5-3 2.5M12.5 15h4.5"/>',
    lock: '<rect x="5" y="10.5" width="14" height="10" rx="1.5"/><path d="M8 10.5V7.5a4 4 0 0 1 8 0v3"/>',
    up: '<path d="M12 19V5M6 11l6-6 6 6"/>',
    swap: '<path d="M4 8h14M14.5 4.5 18 8l-3.5 3.5M20 16H6M9.5 12.5 6 16l3.5 3.5"/>',
    alert: '<path d="M12 3.5 2.8 19.5h18.4z"/><path d="M12 9.5v4.5"/><circle cx="12" cy="16.8" r=".6" class="fill"/>',
    chart: '<path d="M4 20V4M4 20h16"/><path d="M8 16v-4M12 16V8M16 16v-6"/>',
    clock: '<circle cx="12" cy="12" r="8.5"/><path d="M12 7.5V12l3 2"/>',
    megaphone: '<path d="M4 10v4h3l7 4V6l-7 4z"/><path d="M17 9.5a3.5 3.5 0 0 1 0 5"/>',
    trash: '<path d="M4.5 7h15M9.5 7V4.5h5V7M6.5 7l1 13h9l1-13"/>',
    edit: '<path d="M4.5 19.5 5.5 15 15.5 5l3.5 3.5-10 10z"/>',
    check: '<path d="m5 12.5 4.5 4.5L19 7.5"/>',
    shield: '<path d="M12 2.5 4 6v6c0 4.6 3.4 8.4 8 9.5 4.6-1.1 8-4.9 8-9.5V6z"/>',
    sliders: '<path d="M5 20v-6M5 10V4M12 20v-8M12 8V4M19 20v-4M19 12V4M3 14h4M10 8h4M17 16h4"/>',
    list: '<path d="M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01"/>',
    hand: '<path d="M8 13V5.5a1.5 1.5 0 0 1 3 0V11M11 10V4a1.5 1.5 0 0 1 3 0v7M14 10.5V5.5a1.5 1.5 0 0 1 3 0V14c0 4-2.5 6.5-6 6.5-2.6 0-4.2-1.3-5.6-3.6L3.8 14a1.5 1.5 0 0 1 2.5-1.6L8 14.5"/>',
    hourglass: '<path d="M6.5 3.5h11M6.5 20.5h11M7.5 3.5c0 4.5 4.5 5.5 4.5 8.5s-4.5 4-4.5 8.5M16.5 3.5c0 4.5-4.5 5.5-4.5 8.5s4.5 4 4.5 8.5"/>',
    ban: '<circle cx="12" cy="12" r="8.5"/><path d="m6 6 12 12"/>',
    inbox: '<path d="M3.5 13.5 6 5h12l2.5 8.5V19h-17z"/><path d="M3.5 13.5H9a3 3 0 0 0 6 0h5.5"/>',
    checkc: '<circle cx="12" cy="12" r="8.5"/><path d="m8 12.5 2.8 2.8L16.5 9.5"/>',
    hdd: '<rect x="3" y="13" width="18" height="7" rx="1.5"/><path d="M5.5 13 8 5h8l2.5 8M7 16.5h.01"/>',
    play: '<path d="M8 5.5v13l10.5-6.5z" class="fill"/>',
    columns: '<rect x="3.5" y="4.5" width="17" height="15" rx="1.5"/><path d="M9.5 4.5v15M14.5 4.5v15"/>',
    db: '<ellipse cx="12" cy="6" rx="7.5" ry="2.5"/><path d="M4.5 6v12c0 1.4 3.4 2.5 7.5 2.5s7.5-1.1 7.5-2.5V6M4.5 12c0 1.4 3.4 2.5 7.5 2.5s7.5-1.1 7.5-2.5"/>',
    robot: '<rect x="5" y="8" width="14" height="11" rx="2"/><path d="M12 4.5V8M9 13h.01M15 13h.01M9.5 16.5h5"/>',
    palette: '<path d="M12 3.5a8.5 8.5 0 1 0 0 17c1 0 1.5-.7 1.5-1.4 0-1.3-1.2-1.4-1.2-2.6 0-.9.7-1.5 1.6-1.5h2.3a4.3 4.3 0 0 0 4.3-4.3c0-4-3.8-7.2-8.5-7.2z"/><circle cx="8" cy="11" r="1" class="fill"/><circle cx="11" cy="7.5" r="1" class="fill"/><circle cx="15.5" cy="8.5" r="1" class="fill"/>',
  };
  A.icon = function (name, extra) {
    const span = document.createElement('span');
    span.innerHTML = '<svg class="icon ' + (extra || '') + '" viewBox="0 0 24 24" aria-hidden="true">' + (P[name] || P.box) + '</svg>';
    const svg = span.firstChild;
    svg.querySelectorAll('.fill').forEach((n) => { n.setAttribute('fill', 'currentColor'); n.setAttribute('stroke', 'none'); });
    return svg;
  };

  // ---------------------------------------------------------------- API
  A.api = async function (method, path, body) {
    const opts = { method, headers: { 'X-Airlock-CSRF': '1' }, credentials: 'same-origin' };
    if (body !== undefined) { opts.headers['Content-Type'] = 'application/json'; opts.body = JSON.stringify(body); }
    let resp;
    try { resp = await fetch('/api' + path, opts); } catch (e) { throw { status: 0, error: 'Airlock is not reachable. Check your connection.' }; }
    if (resp.status === 401) {
      const body = await resp.clone().json().catch(() => ({}));
      if (body.code !== 'invalid_credentials') { location.href = '/login'; throw { status: 401, error: 'not logged in' }; }
    }
    if (resp.status === 204 || resp.status === 202 || resp.status === 201 && resp.headers.get('Content-Length') === '0') return null;
    const text = await resp.text();
    let data = null;
    try { data = text ? JSON.parse(text) : null; } catch (e) { data = { error: text }; }
    if (!resp.ok) throw Object.assign({ status: resp.status }, data || { error: resp.statusText });
    return data;
  };

  // ---------------------------------------------------------------- formatting
  A.ago = function (t) {
    if (!t) return '-';
    const s = Math.max(0, (Date.now() - new Date(t).getTime()) / 1000);
    return A.dur(s);
  };
  // "5m ago", or "just now" (never "just now ago").
  A.since = function (t) { const d = A.ago(t); return d === 'just now' || d === '-' ? d : d + ' ago'; };
  A.dur = function (s) {
    s = Math.max(0, Math.floor(s));
    if (s < 60) return s < 5 ? 'just now' : s + 's';
    const m = Math.floor(s / 60);
    if (m < 60) return m + 'm';
    const hh = Math.floor(m / 60);
    if (hh < 24) return hh + 'h ' + (m % 60) + 'm';
    return Math.floor(hh / 24) + 'd ' + (hh % 24) + 'h';
  };
  A.until = (t) => (new Date(t).getTime() - Date.now()) / 1000;
  A.gib = function (b) {
    const g = (b || 0) / 1073741824;
    return g >= 10 ? g.toFixed(0) : g.toFixed(1);
  };
  A.quota = function (b) {
    const g = (b || 0) / 1073741824;
    return (Number.isInteger(g) ? g : g.toFixed(1)) + ' GiB';
  };
  A.time = (t) => new Date(t).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  A.date = (t) => new Date(t).toLocaleString([], { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' });
  A.short = (d) => (d || '').replace('sha256:', 'sha256:').slice(0, 15);
  A.label = function (s) { return '#' + s.number + ' ' + s.ref + (s.name ? ' (' + s.name + ')' : ''); };

  // ---------------------------------------------------------------- theme
  A.applyTheme = function (theme) {
    document.documentElement.dataset.theme = theme || 'default';
    try { localStorage.setItem('airlock.theme', theme || 'default'); } catch (e) {}
  };
  try { A.applyTheme(localStorage.getItem('airlock.theme') || 'default'); } catch (e) {}
  A.termTheme = function () {
    const cs = getComputedStyle(document.documentElement);
    const v = (n) => cs.getPropertyValue(n).trim();
    return { background: v('--term'), foreground: v('--termfg'), cursor: v('--accent'), selectionBackground: v('--sel'),
      green: v('--ok'), brightGreen: v('--ok'), yellow: v('--warn'), red: v('--err'), cyan: v('--accent'), brightCyan: v('--accent') };
  };

  // ---------------------------------------------------------------- state
  A.me = null;
  A.listeners = [];
  A.onMe = (fn) => A.listeners.push(fn);
  A.isAdmin = () => A.me && A.me.user.permissions.some((p) => p.startsWith('admin:'));
  A.loadMe = async function () {
    const me = await A.api('GET', '/me');
    const themeChanged = !A.me || A.me.prefs.theme !== me.prefs.theme;
    A.me = me;
    if (themeChanged) A.applyTheme(me.prefs.theme);
    A.updateHeader();
    A.listeners.forEach((fn) => { try { fn(me); } catch (e) { console.error(e); } });
    A.checkToasts();
    return me;
  };
  A.poll = function (ms) {
    setInterval(() => { if (!document.hidden) A.loadMe().catch(() => {}); }, ms || 5000);
  };

  // ---------------------------------------------------------------- header
  A.header = function (opts) {
    opts = opts || {};
    const hdr = h('header', { class: 'hdr' },
      h('a', { class: 'logo', href: '/' }, A.icon('logo'), 'Airlock'),
      opts.crumb ? h('span', { class: 'crumb' }, opts.crumb) : null,
      h('button', { class: 'search', id: 'search', title: 'Command palette', on: { click: () => A.openPalette() } },
        A.icon('search'), h('span', {}, 'Sessions, images, commands…'), h('kbd', { id: 'paletteKey' }, 'Ctrl+Shift+Space')),
      h('span', { class: 'spacer' }),
      h('div', { class: 'meter', id: 'meter', title: 'Your home directory (the only persistent storage)' }),
      h('button', { class: 'avatar', id: 'avatar', on: { click: (e) => A.avatarMenu(e.currentTarget) } }, h('span', { class: 'circle' }, '?'), h('span', { id: 'uname' }, ''), '▾'));
    document.body.prepend(hdr);
    document.addEventListener('keydown', A.globalKeys, true);
  };
  A.updateHeader = function () {
    const me = A.me;
    if (!me) return;
    const m = A.$('#meter');
    if (m) {
      const pct = Math.min(100, me.home.percent || 0);
      A.clear(m).className = 'meter' + (me.home.warn ? ' full' : '');
      m.append(A.icon('home'), h('span', {}, 'Home'), h('span', { class: 'bar' }, h('i', { style: 'width:' + Math.max(pct, me.home.used_bytes > 0 ? 3 : 0) + '%' })),
        h('span', {}, A.gib(me.home.used_bytes) + ' / ' + A.quota(me.home.quota_bytes) + (me.home.warn ? ' !' : '')));
    }
    const av = A.$('#avatar');
    if (av) { av.querySelector('.circle').textContent = (me.user.display_name || me.user.username)[0].toUpperCase(); A.$('#uname').textContent = me.user.username; }
    const pk = A.$('#paletteKey');
    if (pk) pk.textContent = A.paletteKeyLabel();
  };
  A.paletteKeyLabel = () => (A.me && A.me.prefs.palette_key === 'ctrl+shift+l' ? 'Ctrl+Shift+L' : 'Ctrl+Shift+Space');

  A.avatarMenu = function (anchor) {
    const me = A.me;
    if (!me) return;
    const r = anchor.getBoundingClientRect();
    A.menu(r.right - 240, r.bottom + 4, [
      { head: true, node: h('div', { class: 'head' }, h('b', {}, me.user.display_name || me.user.username),
        h('span', { class: 'dim' }, (me.user.roles || []).join(', ') + ' · ' + (me.user.provider_name || me.user.provider) + ' login')) },
      { label: 'All settings…', icon: 'gear', hint: 'theme, font, keys', run: () => (location.href = '/settings') },
      { label: 'Image catalogue', icon: 'box', run: () => (location.href = '/catalogue') },
      { label: 'Keyboard shortcuts', icon: 'terminal', run: A.shortcutsModal },
      { label: 'Help & SSH access', icon: 'help', run: () => (location.href = '/help') },
      A.isAdmin() ? { label: 'Admin', icon: 'shield', run: () => (location.href = '/admin') } : null,
      { sep: true },
      { label: 'Sign out', icon: 'logout', hint: 'sessions keep running', run: A.signOut },
    ], 240);
  };
  A.signOut = function () {
    const f = h('form', { method: 'POST', action: '/logout' });
    document.body.appendChild(f);
    f.submit();
  };

  // ---------------------------------------------------------------- menus
  let openMenu = null;
  A.closeMenu = function () {
    if (openMenu) { openMenu.remove(); openMenu = null; }
    document.removeEventListener('click', A.closeMenu);
  };
  A.menu = function (x, y, items, width) {
    A.closeMenu();
    const m = h('div', { class: 'menu', style: 'left:' + Math.max(4, x) + 'px;top:' + y + 'px;' + (width ? 'width:' + width + 'px' : '') });
    for (const it of items) {
      if (!it) continue;
      if (it.sep) { m.appendChild(h('div', { class: 'sep' })); continue; }
      if (it.head) { m.appendChild(it.node); continue; }
      m.appendChild(h('div', { class: 'item' + (it.disabled ? ' disabled' : ''), title: it.title || null,
        on: { click: (e) => { e.stopPropagation(); A.closeMenu(); it.run && it.run(); } } },
      it.icon ? A.icon(it.icon) : null, h('span', {}, it.label), it.hint ? h('span', { class: 'key' }, it.hint) : null));
    }
    document.body.appendChild(m);
    const r = m.getBoundingClientRect();
    if (r.right > innerWidth - 4) m.style.left = innerWidth - r.width - 4 + 'px';
    if (r.bottom > innerHeight - 4) m.style.top = Math.max(4, y - r.height) + 'px';
    openMenu = m;
    setTimeout(() => { if (openMenu === m) document.addEventListener('click', A.closeMenu, { once: true }); }, 0);
    return m;
  };

  // ---------------------------------------------------------------- modals
  A.modal = function (o) {
    const ov = h('div', { class: 'overlay' });
    const close = () => { ov.remove(); document.removeEventListener('keydown', onKey, true); if (o.onClose) o.onClose(); if (A.refocus) A.refocus(); };
    const onKey = (e) => {
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close(); }
      else if (e.key === 'Enter' && o.enter && !(e.target.tagName === 'TEXTAREA')) { e.preventDefault(); o.enter(); }
    };
    const btns = (o.buttons || []).map((b) => h('button', { class: 'btn' + (b.primary ? ' primary' : '') + (b.danger ? ' danger' : '') + (b.link ? ' link' : ''),
      on: { click: async () => { if (b.onClick) { const keep = await b.onClick(close); if (keep === true) return; } close(); } } }, b.label));
    const m = h('div', { class: 'modal' + (o.wide ? ' wide' : '') + (o.warn ? ' warnm' : '') },
      h('div', { class: 'mh' }, h('b', {}, o.title), o.head || null, h('button', { class: 'btn link x', title: 'Close (Esc)', on: { click: close } }, A.icon('x'))),
      h('div', { class: 'mb' }, o.body),
      btns.length || o.hint ? h('div', { class: 'mf' }, o.hint ? h('span', { class: 'hint' }, o.hint) : null, btns) : null);
    ov.appendChild(m);
    ov.addEventListener('mousedown', (e) => { if (e.target === ov) close(); });
    document.addEventListener('keydown', onKey, true);
    document.body.appendChild(ov);
    const f = m.querySelector('input,textarea,select');
    setTimeout(() => (f ? f.focus() : (m.querySelector('.btn.primary') || m).focus && (m.querySelector('.btn.primary') || m).focus()), 0);
    return { close, el: m };
  };
  A.confirm = function (title, lines, okLabel, opts) {
    opts = opts || {};
    return new Promise((resolve) => {
      let done = false;
      A.modal({ title, warn: opts.warn, body: h('div', {}, lines.map((l) => (typeof l === 'string' ? h('p', {}, l) : l))),
        onClose: () => { if (!done) resolve(false); },
        buttons: [{ label: 'Cancel', link: true }, { label: okLabel, primary: !opts.danger, danger: opts.danger, onClick: () => { done = true; resolve(true); } }] });
    });
  };
  A.alert = function (title, text) { A.modal({ title, warn: true, body: h('p', {}, text), buttons: [{ label: 'OK', primary: true }] }); };
  A.errText = (e) => (e && (e.error || e.message)) || String(e);

  A.shortcutsModal = function () {
    const rows = [[A.paletteKeyLabel(), 'Command palette'], ['N', 'New session (when the terminal is not focused)'], ['R', 'Resume (home screen)'],
      ['Esc', 'Close dialogs and menus'], ['Ctrl-g', 'Always goes to the shell in the web terminal (the SSH prefix is SSH-only)'],
      [((A.me && A.me.prefs.prefix) || 'C-g').replace('C-', 'Ctrl-') + ' q', 'Detach over SSH']];
    A.modal({ title: 'Keyboard shortcuts', body: h('table', { class: 't' }, rows.map((r) => h('tr', {}, h('td', {}, h('kbd', {}, r[0])), h('td', {}, r[1])))),
      buttons: [{ label: 'Close', primary: true }] });
  };

  // ---------------------------------------------------------------- command palette
  A.paletteItems = null; // set by pages: () => [{section, label, hint, icon, run}]
  A.openPalette = function () {
    if (A.$('.palette')) return;
    const ov = h('div', { class: 'overlay', style: 'background:rgba(0,0,0,.25)' });
    const input = h('input', { type: 'text', placeholder: 'Type to filter sessions, images and commands…', 'aria-label': 'Command palette' });
    const list = h('div', { class: 'plist' });
    const pal = h('div', { class: 'palette' }, input, list, h('div', { class: 'foot' }, '↑↓ select · Enter run · Esc close'));
    ov.appendChild(pal);
    let items = [];
    let idx = 0;
    const close = () => { ov.remove(); if (A.refocus) A.refocus(); };
    const all = () => {
      const base = A.paletteItems ? A.paletteItems() : [];
      const sess = (A.me ? A.me.sessions : []).map((s) => ({ section: 'Sessions', icon: 'terminal',
        label: A.label(s), hint: s.state === 'ended' ? 'recreate' : s.state === 'starting' ? 'starting' : 'open',
        run: () => (A.openSession ? A.openSession(s.number) : (location.href = '/workspace?open=' + s.number)) }));
      const airlock = [
        { section: 'Airlock', icon: 'plus', label: 'New session…', hint: 'N', run: () => (A.newSession ? A.newSession() : (location.href = '/workspace?new=1')) },
        { section: 'Airlock', icon: 'home', label: 'Home', run: () => (location.href = '/') },
        { section: 'Airlock', icon: 'box', label: 'Image catalogue', run: () => (location.href = '/catalogue') },
        { section: 'Airlock', icon: 'gear', label: 'All settings…', run: () => (location.href = '/settings') },
        { section: 'Airlock', icon: 'help', label: 'Help & SSH access', run: () => (location.href = '/help') },
        A.isAdmin() ? { section: 'Airlock', icon: 'shield', label: 'Admin', run: () => (location.href = '/admin') } : null,
      ].filter(Boolean);
      return [...sess, ...base, ...airlock];
    };
    const render = () => {
      const q = input.value.toLowerCase().trim();
      items = all().filter((i) => !q || (i.label + ' ' + i.section).toLowerCase().includes(q));
      idx = Math.min(idx, Math.max(0, items.length - 1));
      A.clear(list);
      let sec = '';
      items.forEach((it, i) => {
        if (it.section !== sec) { sec = it.section; list.appendChild(h('div', { class: 'sec' }, sec)); }
        list.appendChild(h('div', { class: 'row' + (i === idx ? ' active' : ''), on: { mousemove: () => { if (idx !== i) { idx = i; render(); } }, click: () => { close(); it.run(); } } },
          A.icon(it.icon || 'terminal'), h('span', {}, it.label), it.hint ? h('span', { class: 'key' }, it.hint) : null));
      });
      if (!items.length) list.appendChild(h('div', { class: 'row dim' }, 'Nothing matches.'));
      const act = list.querySelector('.row.active');
      if (act) act.scrollIntoView({ block: 'nearest' });
    };
    input.addEventListener('input', () => { idx = 0; render(); });
    input.addEventListener('keydown', (e) => {
      if (e.key === 'ArrowDown') { idx = Math.min(items.length - 1, idx + 1); render(); e.preventDefault(); }
      else if (e.key === 'ArrowUp') { idx = Math.max(0, idx - 1); render(); e.preventDefault(); }
      else if (e.key === 'Enter') { const it = items[idx]; if (it) { close(); it.run(); } e.preventDefault(); }
      else if (e.key === 'Escape') { close(); e.preventDefault(); e.stopPropagation(); }
    });
    ov.addEventListener('mousedown', (e) => { if (e.target === ov) close(); });
    document.body.appendChild(ov);
    render();
    input.focus();
  };

  // Only the Shift combination is intercepted, so Ctrl+Space still reaches the shell (Q23).
  A.globalKeys = function (e) {
    const key = A.me && A.me.prefs.palette_key === 'ctrl+shift+l' ? 'l' : ' ';
    if (e.ctrlKey && e.shiftKey && !e.altKey && (e.key.toLowerCase() === key || (key === ' ' && e.code === 'Space'))) {
      e.preventDefault();
      e.stopPropagation();
      A.openPalette();
      return;
    }
    if (e.key === 'Escape') A.closeMenu();
    const t = e.target;
    const typing = t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT' || t.isContentEditable || (t.closest && t.closest('.xterm')));
    if (typing || e.ctrlKey || e.metaKey || e.altKey || A.$('.overlay')) return;
    if (A.letterKeys && A.letterKeys[e.key.toLowerCase()]) { e.preventDefault(); A.letterKeys[e.key.toLowerCase()](); }
  };

  // ---------------------------------------------------------------- toasts
  const toasts = new Map(); // key -> {el, order}
  let toastBox = null;
  const dismissed = JSON.parse(sessionStorage.getItem('airlock.dismissed') || '{}');
  const saveDismissed = () => sessionStorage.setItem('airlock.dismissed', JSON.stringify(dismissed));
  A.toast = function (key, o) {
    if (!toastBox) { toastBox = h('div', { class: 'toasts' }); document.body.appendChild(toastBox); }
    const close = () => A.dismissToast(key);
    const el = h('div', { class: 'toast ' + (o.kind || 'warn'), role: 'status' },
      h('span', { class: 'ti' }, o.kind === 'info' ? 'i' : '!'),
      h('div', { class: 'tb' }, h('div', { class: 'tt' }, o.title), o.meter !== undefined ? h('div', { class: 'qbar' }, h('i', { style: 'width:' + o.meter + '%' })) : null,
        o.text ? h('div', { class: 'td' }, o.text) : null,
        o.actions && o.actions.length ? h('div', { class: 'ta' }, o.actions.map((a) => h('button', { class: 'btn sm' + (a.primary ? ' primary' : ' link'),
          on: { mousedown: (e) => e.preventDefault(), click: () => { a.run(); if (!a.keep) close(); } } }, a.label))) : null),
      h('button', { class: 'x', title: 'Dismiss', on: { mousedown: (e) => e.preventDefault(), click: () => { if (o.onDismiss) o.onDismiss(); close(); } } }, A.icon('x')));
    const old = toasts.get(key);
    if (old) old.el.replaceWith(el);
    toasts.set(key, { el, order: old ? old.order : Date.now() });
    A.layoutToasts();
  };
  A.dismissToast = function (key) {
    const t = toasts.get(key);
    if (t) { t.el.remove(); toasts.delete(key); A.layoutToasts(); }
  };
  A.hasToast = (key) => toasts.has(key);
  A.layoutToasts = function () {
    if (!toastBox) return;
    const list = [...toasts.values()].sort((a, b) => a.order - b.order);
    A.clear(toastBox);
    const cap = 3; // Q31 PoC default: stack cap 3 plus "+N more"
    list.slice(0, cap).forEach((t) => toastBox.appendChild(t.el));
    if (list.length > cap) toastBox.appendChild(h('div', { class: 'toast-more', title: 'Dismiss one to see the next' }, '+' + (list.length - cap) + ' more'));
    const motd = A.$('.motd');
    if (motd) motd.classList.toggle('shift', toasts.size > 0);
  };

  // idle (Q29/Q31) and quota toasts, ended-session notices, MOTD
  A.checkToasts = function () {
    const me = A.me;
    if (!me || A.noToasts) return;
    // idle: first warning at <= min(30 min, 80% of the timeout), reminder at <= min(5 min, 20%)
    const live = new Set();
    for (const s of me.sessions) {
      if (s.state !== 'running' || s.attached || !s.idle_ends_at) continue;
      const left = A.until(s.idle_ends_at);
      const tmo = me.policy.idle_timeout_sec;
      const first = Math.min(1800, tmo * 0.8), remind = Math.min(300, tmo * 0.2);
      const key = 'idle-' + s.number + '-' + (s.detached_at || '');
      live.add('idle-' + s.number);
      const stage = left <= remind ? 'remind' : left <= first ? 'first' : null;
      if (!stage || dismissed[key] === 'stop' || dismissed[key] === stage || (stage === 'first' && dismissed[key] === 'remind')) {
        if (!stage) A.dismissToast('idle-' + s.number);
        continue;
      }
      A.toast('idle-' + s.number, { kind: 'warn', title: A.label(s) + ' stops in ' + A.dur(Math.max(60, left)).replace('just now', '1m'),
        text: 'No terminal attached for ' + A.ago(s.detached_at || s.started_at) + ' (policy: ' + me.policy.text + '). Attaching resets the timer.',
        onDismiss: () => { dismissed[key] = stage; saveDismissed(); },
        actions: [{ label: 'Keep alive · open #' + s.number + ' in a tab', primary: true, run: () => (A.openSession ? A.openSession(s.number) : (location.href = '/workspace?open=' + s.number)) },
          { label: 'Let it stop', run: () => { dismissed[key] = 'stop'; saveDismissed(); } }] });
    }
    for (const k of toasts.keys()) if (k.startsWith('idle-') && !live.has(k)) A.dismissToast(k);
    // quota: >= 90 %, remind again at 98 %
    if (!A.inlineQuota) {
      const pct = me.home.percent;
      const stage = pct >= 98 ? '98' : pct >= 90 ? '90' : null;
      if (!stage) A.dismissToast('quota');
      else if (dismissed.quota !== stage && dismissed.quota !== '98') {
        A.toast('quota', { kind: 'err', title: 'Home is ' + pct.toFixed(0) + '% full · ' + A.gib(me.home.used_bytes) + ' / ' + A.quota(me.home.quota_bytes), meter: Math.min(100, pct),
          text: me.home.full ? 'New sessions are blocked until you free up space in ~.' : 'When it is full, new sessions are blocked. Delete files in ~ or ask an admin for more space.',
          onDismiss: () => { dismissed.quota = stage; saveDismissed(); },
          actions: [{ label: 'Manage storage…', primary: true, run: A.storageModal }, stage === '90' ? { label: 'Remind me at 98%', run: () => { dismissed.quota = '90'; saveDismissed(); } } : null].filter(Boolean) });
      }
    }
    // ended-session notices (UX §1.2), workspace only (home shows them inline)
    for (const k of [...toasts.keys()]) {
      if (k.startsWith('ended-') && !me.sessions.some((s) => s.notice && 'ended-' + s.number === k)) A.dismissToast(k);
    }
    if (!A.inlineNotices) {
      for (const s of me.sessions) {
        if (!s.notice || A.hasToast('ended-' + s.number)) continue;
        A.toast('ended-' + s.number, { kind: 'warn', title: A.label(s) + ' ended', text: 'Reason: ' + s.ended_text + (s.ended_at ? ' at ' + A.time(s.ended_at) : '') + '. Everything outside your home directory was reset.',
          onDismiss: () => A.api('POST', '/sessions/' + s.number + '/seen').catch(() => {}),
          actions: [{ label: 'Recreate', primary: true, run: () => { A.api('POST', '/sessions/' + s.number + '/seen').catch(() => {}); A.relaunch(s, false).then((r) => r && A.openSession && A.openSession(s.number)); } },
            { label: 'Remove', run: () => A.api('POST', '/sessions/' + s.number + '/remove').then(A.loadMe).catch((e) => A.alert('Can\'t remove', A.errText(e))) },
            { label: 'Later', run: () => A.api('POST', '/sessions/' + s.number + '/seen').catch(() => {}) }] });
      }
    }
    A.showMOTD();
  };
  A.storageModal = function () {
    const me = A.me;
    A.modal({ title: 'Your home directory', body: h('div', {},
      h('div', { class: 'kv2' }, h('span', { class: 'dim' }, 'Used'), h('span', {}, A.gib(me.home.used_bytes) + ' GiB of ' + A.quota(me.home.quota_bytes) + ' (' + me.home.percent.toFixed(0) + '%)'),
        h('span', { class: 'dim' }, 'Volume'), h('span', { class: 'mono' }, me.home.volume + ' · pool ' + me.home.pool),
        h('span', { class: 'dim' }, 'Measured'), h('span', {}, me.home.measured_at ? A.since(me.home.measured_at) : 'not yet')),
      h('p', { style: 'margin-top:12px' }, 'Home (~) is the only persistent storage and is mounted in every session. Find big files from a session with ',
        h('code', {}, 'du -sh ~/* ~/.[!.]* | sort -h'), '. The size is a soft quota in this PoC: when it is full, new sessions are blocked.'),
      h('p', { class: 'dim' }, 'Need more space? Ask an Airlock admin to raise your home quota.')), buttons: [{ label: 'Close', primary: true }] });
  };

  // MOTD: centre-bottom toast, shown again only when the text changes.
  A.showMOTD = function () {
    const me = A.me;
    const cur = A.$('.motd');
    if (!me.motd || me.prefs.motd_seen === me.motd_hash) { if (cur) cur.remove(); return; }
    if (cur && cur.dataset.hash === me.motd_hash) return;
    if (cur) cur.remove();
    const el = h('div', { class: 'motd', dataset: { hash: me.motd_hash } }, A.icon('megaphone'),
      h('div', { class: 'tb' }, h('b', {}, 'Message of the day'), h('div', { class: 'td' }, me.motd)),
      h('button', { class: 'x', title: 'Dismiss', on: { click: () => { el.remove(); me.prefs.motd_seen = me.motd_hash; A.api('PUT', '/prefs', { motd_seen: me.motd_hash }).catch(() => {}); } } }, A.icon('x')));
    document.body.appendChild(el);
    A.layoutToasts();
  };

  // ---------------------------------------------------------------- session actions shared by home + workspace
  // relaunch: restart (running) or recreate (ended); asks "use newer / keep current" when the tag moved, and offers the
  // newest tag of the image when the session's tag was deprecated (Q41, work item 08 E4). tag: '' = keep, else switch.
  A.relaunch = async function (s, restart, useNewer, tag) {
    const action = restart ? 'restart' : 'recreate';
    const verb = restart ? 'Restart' : 'Recreate';
    if (tag === undefined && s.tag_deprecated && s.newest_tag && s.newest_tag !== s.tag) {
      const pick = await new Promise((resolve) => {
        let done = false;
        A.modal({ title: verb + ' #' + s.number + ' ' + s.ref, warn: true, onClose: () => { if (!done) resolve(null); },
          body: h('div', {}, h('p', {}, h('code', {}, s.tag), ' is deprecated' + (s.tag_eol ? ' and reaches its end of life on ' + s.tag_eol : '') + '. The newest tag of ', h('code', {}, s.image), ' is ', h('code', {}, s.newest_tag), '.'),
            h('p', { class: 'dim' }, verb + ' recreates the container: your home is kept, everything else is reset.')),
          buttons: [{ label: 'Cancel', link: true }, { label: 'Keep ' + s.tag, onClick: () => { done = true; resolve(''); } },
            { label: 'Use ' + s.newest_tag, primary: true, onClick: () => { done = true; resolve(s.newest_tag); } }] });
      });
      if (pick === null) return null;
      tag = pick;
    }
    try {
      const body = useNewer === undefined ? {} : { use_newer: useNewer };
      if (tag) body.tag = tag;
      const res = await A.api('POST', '/sessions/' + s.number + '/' + action, body);
      await A.loadMe().catch(() => {});
      return res;
    } catch (e) {
      if (e.code === 'newer_available') {
        const d = e.details || {};
        const choice = await new Promise((resolve) => {
          let done = false;
          A.modal({ title: verb + ' #' + s.number + ' ' + s.ref, warn: true, onClose: () => { if (!done) resolve(null); },
            body: h('div', {}, h('p', {}, 'A newer ', h('code', {}, s.ref), ' is available' + (d.newer_created ? ' (published ' + A.since(d.newer_created) + ')' : '') + '.'),
              h('div', { class: 'cmp' }, h('span', { class: 'dim' }, 'Current'), h('span', {}, d.current_version || '?'), h('span', {}, A.short(d.current_digest) + '  (this session)'),
                h('span', { class: 'dim' }, 'Newer'), h('span', {}, d.newer_version || '?'), h('span', {}, A.short(d.newer_digest))),
              h('p', { class: 'dim' }, verb + ' recreates the container: your home is kept, everything else is reset.')),
            buttons: [{ label: 'Cancel', link: true }, { label: 'Keep current version', onClick: () => { done = true; resolve(false); } },
              { label: 'Use newer', primary: true, onClick: () => { done = true; resolve(true); } }] });
        });
        if (choice === null) return null;
        return A.relaunch(s, restart, choice, tag || '');
      }
      if (e.code === 'limit') A.alert('Can\'t start a new session', 'You already have ' + (e.details ? e.details.active + ' of ' + e.details.max : 'the maximum number of') + ' sessions. Stop or remove one you don\'t need, or ask an admin to raise your limit.');
      else A.alert('Can\'t ' + action + ' #' + s.number, A.errText(e));
      return null;
    }
  };
  A.confirmRestart = async function (s) {
    const ok = await A.confirm('Restart #' + s.number + ' ' + s.ref + '?', ['Restart recreates the container: running processes are killed, your home (~) is kept and everything else is reset.'], 'Restart');
    if (!ok) return null;
    return A.relaunch(s, true);
  };
  A.confirmStop = async function (s) {
    const ok = await A.confirm('Stop #' + s.number + ' ' + s.ref + '?', ['Running processes are killed and the container is removed.', 'Your home (~) is kept; you can recreate the session later.'], 'Stop', { danger: true });
    if (!ok) return false;
    try { await A.api('POST', '/sessions/' + s.number + '/stop'); await A.loadMe(); return true; } catch (e) { A.alert('Can\'t stop #' + s.number, A.errText(e)); return false; }
  };
  A.confirmRemove = async function (s) {
    const ok = await A.confirm('Remove #' + s.number + ' ' + s.ref + '?', ['This removes the session from your list. It can\'t be undone.', 'Your home (~) is not touched.'], 'Remove', { danger: true, warn: true });
    if (!ok) return false;
    try { await A.api('POST', '/sessions/' + s.number + '/remove'); await A.loadMe(); return true; } catch (e) { A.alert('Can\'t remove #' + s.number, A.errText(e)); return false; }
  };

  // Step-up before adding an SSH key (UX §2.8, auth APPROVED "stepup"). Valid for 5 minutes (Q44): inside that window
  // nothing is asked. Local and LDAP accounts confirm with their password (the Core checks LDAP users against the
  // directory); OIDC accounts sign in again at the IdP in a popup (prompt=login, max_age=0).
  A.reauth = function () {
    if (A.me && A.me.fresh) return Promise.resolve(true);
    if (A.me && A.me.user.provider === 'oidc') return A.reauthSSO();
    return new Promise((resolve) => {
      let done = false;
      const pw = h('input', { type: 'password', autocomplete: 'current-password', style: 'width:100%' });
      const err = h('div', { class: 'error-line' });
      const submit = async (close) => {
        try { await A.api('POST', '/web/reauth', { password: pw.value }); done = true; resolve(true); close(); A.loadMe().catch(() => {}); }
        catch (e) { err.textContent = A.errText(e); pw.select(); }
        return true;
      };
      const m = A.modal({ title: [A.icon('lock'), ' Confirm it\'s you'], onClose: () => { if (!done) resolve(false); },
        body: h('div', {}, h('p', { class: 'dim' }, 'Enter your password to add an SSH key.'), pw, err),
        enter: () => submit(m.close),
        buttons: [{ label: 'Cancel', link: true }, { label: 'Confirm', primary: true, onClick: (close) => submit(close) }] });
    });
  };

  // OIDC step-up: a popup to the IdP. The popup's last page posts a message and closes; the modal also polls
  // /api/me (fresh) in case the IdP cut the popup's link to this window. "Continue in this tab" does a full redirect
  // and comes back to the SSH keys page, which then opens "New key".
  A.reauthSSO = function () {
    const name = A.me.user.provider_name || 'SSO';
    const start = '/login/oidc/start?purpose=stepup&return=' + encodeURIComponent(location.pathname + '#sshkeys-new');
    return new Promise((resolve) => {
      let done = false, popup = null, timer = null, m = null;
      const err = h('div', { class: 'error-line' });
      const finish = (ok, msg) => {
        if (done) return;
        done = true;
        clearInterval(timer);
        window.removeEventListener('message', onMsg);
        try { if (popup && !popup.closed) popup.close(); } catch (e) {}
        if (m) m.close();
        if (msg) A.alert('Confirm it\'s you', msg);
        if (ok) A.loadMe().catch(() => {});
        resolve(ok);
      };
      const onMsg = (e) => {
        if (e.origin !== location.origin || !e.data || e.data.type !== 'airlock-stepup') return;
        finish(!!e.data.ok, e.data.ok ? '' : e.data.error);
      };
      const poll = () => A.api('GET', '/me').then((me) => { if (me.fresh) finish(true); }).catch(() => {});
      const waiting = () => {
        const el = m.el;
        A.clear(el.querySelector('.mh b')).append(h('span', { class: 'spin' }), ' Waiting for ' + name + '…');
        A.clear(el.querySelector('.mb'));
        el.querySelector('.mb').style.display = 'none';
        const mf = el.querySelector('.mf');
        A.clear(mf).append(h('button', { class: 'btn', on: { click: () => finish(false) } }, 'Cancel'));
      };
      window.addEventListener('message', onMsg);
      m = A.modal({ title: [A.icon('lock'), ' Confirm it\'s you'], onClose: () => finish(false),
        body: h('div', {}, h('p', { class: 'dim' }, 'Sign in again to add an SSH key.'), err),
        hint: h('span', {}, 'Popup blocked? ', h('a', { href: start }, 'Continue in this tab')),
        buttons: [{ label: 'Cancel', link: true }, { label: 'Continue with ' + name, primary: true, onClick: () => {
          popup = window.open(start, 'airlock-stepup', 'popup,width=520,height=680');
          if (!popup) { err.textContent = 'The popup was blocked.'; return true; }
          waiting();
          timer = setInterval(poll, 1500);
          return true;
        } }] });
    });
  };

  // Quick client-side key check (the Core validates again and is the authority).
  A.checkKey = function (line) {
    const s = (line || '').trim();
    if (/PRIVATE KEY|PuTTY-User-Key-File/i.test(s)) return 'This looks like a private key. Never paste it anywhere. Paste the .pub file.';
    if (!s) return 'Paste a public key.';
    if (s.split('\n').filter((l) => l.trim()).length > 1) return 'Paste exactly one key, on one line.';
    const f = s.split(/\s+/);
    if (f[0] === 'ssh-dss') return 'DSA keys (ssh-dss) are not allowed. Use ed25519.';
    if (/-cert-v01@openssh\.com$/.test(f[0])) return 'SSH certificates are not supported here. Paste the plain public key (.pub).';
    const ok = ['ssh-ed25519', 'ecdsa-sha2-nistp256', 'ecdsa-sha2-nistp384', 'ecdsa-sha2-nistp521', 'ssh-rsa', 'sk-ssh-ed25519@openssh.com', 'sk-ecdsa-sha2-nistp256@openssh.com'];
    if (!ok.includes(f[0])) return /=/.test(f[0]) ? 'Remove the authorized_keys options (like from= or command=) in front of the key.' : 'Unknown key type "' + f[0].slice(0, 30) + '".';
    if (!f[1] || !/^[A-Za-z0-9+/]+=*$/.test(f[1])) return 'This is not a valid SSH public key. Paste the whole line from your .pub file.';
    return '';
  };

  A.boot = async function (opts) {
    A.header(opts);
    try { await A.loadMe(); } catch (e) { if (e.status !== 401) A.alert('Airlock is not reachable', A.errText(e)); throw e; }
    A.poll(opts && opts.poll);
  };
})();
