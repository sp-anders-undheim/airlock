/* Shared catalogue pieces (stage C5, mockups/web/image-catalogue APPROVED round 02 A): search, tool filter, tag
   lists (3 newest + "Show all"), the user-list row and the Start session modal. Used by the user catalogue, the
   workspace New session modal and the admin add-image preview. */
'use strict';
(function () {
  const A = window.Airlock, h = A.h;
  const C = (A.cat = {});

  C.COLS = [['description', 'Description'], ['tools', 'Tools'], ['default_tag', 'Default tag'], ['tags', 'Tags'], ['registry', 'Registry']];
  C.NEWEST = 3;

  // A tool chip "ansible-core 2.18" filters as "ansible-core".
  C.toolName = (t) => String(t).trim().split(/\s+/)[0].toLowerCase();
  C.allTools = (cat) => [...new Set(cat.flatMap((c) => (c.tools || []).map(C.toolName)))].filter(Boolean).sort();
  C.matches = function (c, q, tool) {
    if (tool && !(c.tools || []).some((t) => C.toolName(t) === tool)) return false;
    if (!q) return true;
    q = q.toLowerCase();
    return c.name.toLowerCase().includes(q) || (c.description || '').toLowerCase().includes(q) || (c.tools || []).some((t) => t.toLowerCase().includes(q));
  };

  C.usable = (t) => !t.end_of_life;
  // latest when usable, else the newest usable tag (tags come newest first from the Core).
  C.defaultTag = (c) => c.tags.find((t) => t.tag === 'latest' && C.usable(t)) || c.tags.find(C.usable) || null;
  C.counts = (c) => ({ total: c.tags.length, dep: c.tags.filter((t) => t.deprecated && !t.end_of_life).length, eol: c.tags.filter((t) => t.end_of_life).length });

  // The user's live sessions on this image.
  C.mySessions = (c) => ((A.me && A.me.sessions) || []).filter((s) => s.image === c.name && s.state !== 'ended');
  // A session on this tag that runs an older build than the tag now points to.
  C.newerThan = function (c, t) {
    return C.mySessions(c).find((s) => s.tag === t.tag && (s.newer_digest || (t.version && s.version && s.version !== t.version))) || null;
  };
  C.isNew = (t) => !t.moving && t.published_at && Date.now() - new Date(t.published_at).getTime() < 7 * 86400000;

  // Tags to list: the newest N (always including the selected one) or all of them.
  C.visibleTags = function (c, showAll, selected) {
    if (showAll || c.tags.length <= C.NEWEST) return c.tags;
    const top = c.tags.slice(0, C.NEWEST);
    const sel = c.tags.find((t) => t.tag === selected);
    return sel && !top.includes(sel) ? [...top, sel] : top;
  };
  C.showAllLabel = function (c) {
    const n = C.counts(c), extra = [];
    if (n.dep) extra.push(n.dep + ' deprecated');
    if (n.eol) extra.push(n.eol + ' end of life');
    return 'Show all ' + n.total + ' tags' + (extra.length ? ' (' + extra.join(', ') + ')' : '');
  };

  // Status nodes for one tag: default badge, moving, newer than your session, deprecated / end of life, new.
  C.tagInfo = function (c, t, isDefault) {
    const out = [];
    if (t.end_of_life) return [h('span', { class: 'err' }, '✗ end of life · can\'t be used for new sessions')];
    if (isDefault) out.push(h('span', { class: 'tbadge' }, 'default'));
    if (t.moving) out.push(h('span', { class: 'dim' }, 'moving' + (t.published_at ? ' · moved ' + A.since(t.published_at) : '')));
    if (t.deprecated) out.push(h('span', { class: 'warn' }, '! deprecated' + (t.eol ? ' · EOL ' + t.eol : '')));
    else if (C.isNew(t)) out.push(h('span', { class: 'ok' }, 'new'));
    const s = C.newerThan(c, t);
    if (s) out.push(h('span', { class: 'acc', style: 'display:block' }, '↑ newer than your session #' + s.number + (s.version ? ' (runs ' + s.version + ')' : '')));
    return out;
  };

  const chips = (tools, max) => {
    const list = tools || [];
    const shown = list.slice(0, max);
    return h('span', { class: 'tchips', title: list.length ? 'Tools: ' + list.join(', ') : null }, shown.map((t) => h('span', {}, t)),
      list.length > max ? h('span', { class: 'more', title: 'Tools: ' + list.join(', ') }, '+' + (list.length - max)) : null);
  };
  C.chips = chips;

  // One row of the user list. opts: hidden (Set of column keys), focused, onStart, onFav, onFocus, preview.
  C.userRow = function (c, opts) {
    opts = opts || {};
    const hid = opts.hidden || new Set();
    const d = C.defaultTag(c);
    const n = C.counts(c);
    const newer = d && C.newerThan(c, d);
    const star = h('button', { class: 'star' + (c.favourite ? ' on' : ''), title: c.favourite ? 'Remove from favourites (f)' : 'Add to favourites (f)', 'aria-label': 'Favourite',
      tabIndex: -1, on: { click: (e) => { e.stopPropagation(); if (opts.onFav) opts.onFav(c); } } }, c.favourite ? '★' : '☆');
    const cells = [h('td', { class: 'cstar' }, star), h('td', { class: 'cname mono' }, h('b', {}, c.name))];
    if (!hid.has('description')) cells.push(h('td', { class: 'cdesc', title: c.description || '' }, c.description || ''));
    if (!hid.has('tools')) cells.push(h('td', { class: 'ctools' }, chips(c.tools, hid.has('description') ? 8 : 4)));
    if (!hid.has('default_tag')) cells.push(h('td', { class: 'cdef mono' }, d ? [d.tag, d.version && d.version !== d.tag ? h('span', { class: 'dim' }, ' = ' + d.version) : null,
      newer ? h('span', { class: 'acc', title: 'newer than your session #' + newer.number }, ' ↑') : null] : h('span', { class: 'dim' }, 'no usable tag')));
    if (!hid.has('tags')) cells.push(h('td', { class: 'ctags' }, n.total + ' tag' + (n.total === 1 ? '' : 's'), n.dep ? h('span', { class: 'warn' }, ' · ' + n.dep + ' dep.') : null));
    if (!hid.has('registry')) cells.push(h('td', { class: 'creg mono dim' }, c.registry || ''));
    cells.push(h('td', { class: 'cgo' }, h('button', { class: 'gobtn', title: 'Start session (Enter)', 'aria-label': 'Start session', tabIndex: -1, disabled: !d,
      on: { click: (e) => { e.stopPropagation(); if (opts.onStart) opts.onStart(c); } } }, A.icon('play'))));
    return h('tr', { class: 'crow' + (opts.focused ? ' focus' : ''), dataset: { name: c.name },
      on: { click: () => opts.onFocus && opts.onFocus(c), dblclick: () => opts.onStart && opts.onStart(c) } }, cells);
  };
  // Column widths (fixed table layout) in the same order as the cells.
  C.colgroup = function (hidden) {
    const w = { star: 30, name: 'var(--cw-name)', description: null, tools: 'var(--cw-tools)', default_tag: 'var(--cw-def)', tags: 'var(--cw-tags)', registry: 'var(--cw-reg)', go: 46 };
    const keys = ['star', 'name', ...C.COLS.map((x) => x[0]).filter((k) => !hidden.has(k)), 'go'];
    const flex = hidden.has('description') ? (hidden.has('tools') ? 'name' : 'tools') : 'description';
    return h('colgroup', {}, keys.map((k) => h('col', { style: k === flex ? '' : 'width:' + (typeof w[k] === 'number' ? w[k] + 'px' : w[k]) })));
  };
  C.headCells = function (hidden, sortHead) {
    return [h('th', {}), h('th', {}, sortHead || 'Image'), ...C.COLS.filter(([k]) => !hidden.has(k)).map(([, l]) => h('th', {}, l)), h('th', {})];
  };

  const toFav = async (c) => {
    await A.api(c.favourite ? 'DELETE' : 'PUT', '/favourites/' + encodeURIComponent(c.name));
    c.favourite = !c.favourite;
    A.loadMe().catch(() => {});
  };
  C.toggleFavourite = toFav;

  // Start session modal: 3 newest approved tags + "Show all", About, optional name. opts.onFav(c) after a favourite toggle.
  C.startModal = function (c, opts) {
    opts = opts || {};
    const me = A.me;
    const st = { tag: (C.defaultTag(c) || {}).tag, all: false };
    const def = st.tag;
    const left = h('div', { class: 'smleft' }), err = h('div', { class: 'error-line' });
    const nameIn = h('input', { type: 'text', maxLength: 32, placeholder: 'optional', style: 'width:100%' });
    const hint = h('span', {});
    const blocked = me.limits.active >= me.limits.max_sessions ? 'You already have ' + me.limits.active + ' of ' + me.limits.max_sessions + ' sessions. Stop or remove one first.'
      : me.home.full ? 'Your home is full. Free up space before starting a new session.' : '';
    const draw = () => {
      const tags = C.visibleTags(c, st.all, st.tag);
      const t = h('table', { class: 'stags' });
      for (const tg of tags) {
        const sel = tg.tag === st.tag;
        const pick = () => { if (C.usable(tg)) { st.tag = tg.tag; draw(); } };
        t.append(h('tr', { class: (sel ? 'sel' : '') + (tg.end_of_life ? ' eol' : ''), title: tg.end_of_life ? 'End of life since ' + tg.eol + ': not available for new sessions' : '', on: { click: pick } },
          h('td', { style: 'width:22px' }, h('input', { type: 'radio', name: 'smtag', checked: sel, disabled: tg.end_of_life, tabIndex: -1 })),
          h('td', { class: 'mono' }, h('b', {}, tg.tag), tg.version && tg.version !== tg.tag ? h('span', { class: 'dim' }, ' = ' + tg.version) : null),
          h('td', { class: 'dim', style: 'white-space:nowrap' }, tg.moving || !tg.published_at ? '' : A.since(tg.published_at)),
          h('td', {}, C.tagInfo(c, tg, tg.tag === def))));
      }
      const n = C.counts(c);
      const moving = c.tags.filter((x) => x.moving).map((x) => x.tag);
      A.clear(left).append(h('div', { class: 'sect' }, 'Tag · ' + (st.all || n.total <= C.NEWEST ? 'all ' + n.total : C.NEWEST + ' newest of ' + n.total)), t,
        n.total > C.NEWEST ? h('button', { class: 'btn link showall', on: { click: () => { st.all = !st.all; draw(); } } }, st.all ? '▴ Show the ' + C.NEWEST + ' newest only' : '▾ ' + C.showAllLabel(c)) : null,
        moving.length ? h('p', { class: 'dim', style: 'font-size:12px;margin-top:10px' }, 'Moving tags (', moving.map((m, i) => [i ? ', ' : '', h('code', {}, m)]), ') can move to a newer version; a restart then offers it. Pin a number to stay put.') : null);
      const cur = c.tags.find((x) => x.tag === st.tag);
      A.clear(hint).append(cur ? ['Starts ', h('b', { class: 'mono' }, c.name + ':' + cur.tag), cur.version && cur.version !== cur.tag ? ' = ' + cur.version : ''] : 'No usable tag');
    };
    const mine = C.mySessions(c);
    const links = [c.docs_url ? h('a', { href: c.docs_url, target: '_blank', rel: 'noopener noreferrer' }, 'Docs ↗') : null, c.source_url ? h('a', { href: c.source_url, target: '_blank', rel: 'noopener noreferrer' }, 'Source ↗') : null].filter(Boolean);
    const right = h('div', { class: 'smright' }, h('div', { class: 'sect' }, 'About'), c.tools && c.tools.length ? h('div', { class: 'tchips wrap' }, c.tools.map((x) => h('span', {}, x))) : null,
      h('div', { class: 'kv2 smkv' }, h('span', { class: 'dim' }, 'Image'), h('span', { class: 'mono' }, c.repository),
        h('span', { class: 'dim' }, 'Registry'), h('span', { class: 'mono' }, c.registry),
        links.length ? [h('span', { class: 'dim' }, 'Links'), h('span', {}, links.map((l, i) => [i ? ' · ' : '', l]))] : null,
        mine.length ? [h('span', { class: 'dim' }, 'Yours'), h('span', {}, mine.map((s) => 'session #' + s.number + ' (' + (s.version ? 'runs ' + s.version : s.tag) + ')').join(', '))] : null),
      h('div', { class: 'sect', style: 'margin-top:16px' }, 'Session'), h('label', { class: 'dim', style: 'font-size:12px' }, 'Name (optional)'), nameIn,
      h('div', { class: 'dim', style: 'font-size:12px;margin-top:6px' }, me.limits.cpus + ' CPU · ' + A.quota(me.limits.memory_mib * 1048576) + ' RAM · home /home/' + me.user.username + ' · session ' + (me.limits.active + 1) + ' of ' + me.limits.max_sessions),
      blocked ? h('div', { class: 'error-line' }, blocked) : null, err);
    let busy = false;
    const start = async (close) => {
      if (busy || blocked || !st.tag) return true;
      busy = true;
      try {
        const s = await A.api('POST', '/sessions', { image: c.name, tag: st.tag, name: nameIn.value.trim() });
        close();
        if (opts.onStarted) opts.onStarted(s); else location.href = '/workspace?open=' + s.number;
      } catch (e) { err.textContent = A.errText(e); }
      busy = false;
      return true;
    };
    const favLabel = () => (c.favourite ? '★ Unfavourite' : '☆ Favourite');
    const m = A.modal({ title: 'Start session · ' + c.name, wide: true, head: h('span', { class: 'dim', style: 'font-size:13px' }, c.description || ''),
      body: h('div', { class: 'smbody' }, left, right), hint,
      enter: () => start(m.close),
      buttons: [{ label: favLabel(), onClick: async () => { try { await toFav(c); if (opts.onFav) opts.onFav(c); favBtn().textContent = favLabel(); } catch (e) { err.textContent = A.errText(e); } return true; } },
        { label: ['Cancel ', h('kbd', {}, 'Esc')] }, { label: [A.icon('play'), ' Start session ', h('kbd', {}, '⏎')], primary: true, onClick: (close) => start(close) }] });
    const favBtn = () => m.el.querySelector('.mf .btn');
    if (blocked) m.el.querySelector('.mf .btn.primary').disabled = true;
    m.el.addEventListener('keydown', (e) => {
      if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
      const tags = C.visibleTags(c, st.all, st.tag).filter(C.usable);
      const i = tags.findIndex((x) => x.tag === st.tag);
      const nx = tags[Math.max(0, Math.min(tags.length - 1, i + (e.key === 'ArrowDown' ? 1 : -1)))];
      if (nx) { st.tag = nx.tag; draw(); }
      e.preventDefault();
    });
    draw();
    setTimeout(() => nameIn.focus(), 0);
    return m;
  };
})();
