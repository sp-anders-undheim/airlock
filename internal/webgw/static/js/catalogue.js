/* User image catalogue (UX §4, mockups/web/image-catalogue APPROVED round 02 A "Console"): one dense table with
   search, tool filter, grouping, favourites first, sortable name, column chooser and a Start session modal.
   The view (sort, grouping, favourites first, hidden columns) is saved per user (prefs.catalogue_view, E1). */
'use strict';
(function () {
  const A = window.Airlock, h = A.h, C = A.cat;
  const root = A.$('#cbody');
  let cat = [], view = null, q = '', tool = '', focus = null, colsPop = null;
  const collapsed = new Set();
  const searchIn = h('input', { type: 'text', placeholder: 'Search images, tools, descriptions…', 'aria-label': 'Search images' });
  const toolSel = h('select', { 'aria-label': 'Tool filter' });
  const bar = h('div', { class: 'ctool' }), wrap = h('div', { class: 'ctable' });
  const DEFAULT = { sort: 'asc', group_by: 'group', fav_first: true, hidden: [] };

  let saveTimer = null;
  const saveView = () => {
    clearTimeout(saveTimer);
    saveTimer = setTimeout(() => A.api('PUT', '/prefs', { catalogue_view: view }).then((p) => { if (A.me) A.me.prefs = p; }).catch(() => {}), 400);
  };
  const hidden = () => {
    const s = new Set(view.hidden);
    if (view.group_by === 'registry') s.add('registry');
    return s;
  };

  // Sections: ★ Favourites (when "★ first"), then groups A–Z with "Other" last (E2), or registries A–Z, or one flat list.
  function sections() {
    const vis = cat.filter((c) => C.matches(c, q, tool));
    const dir = view.sort === 'desc' ? -1 : 1;
    const byName = (a, b) => dir * a.name.localeCompare(b.name);
    const out = [];
    let rest = vis;
    if (view.fav_first) {
      const favs = vis.filter((c) => c.favourite);
      if (favs.length) out.push({ key: '★', title: '★ Favourites', items: favs.sort(byName) });
      rest = vis.filter((c) => !c.favourite);
    }
    if (view.group_by === 'none') {
      if (rest.length) out.push({ key: '*', title: view.fav_first && out.length ? 'All images' : '', items: rest.sort(byName) });
      return { out, vis };
    }
    const keyOf = (c) => (view.group_by === 'registry' ? c.registry : c.group) || '';
    const keys = [...new Set(rest.map(keyOf))].sort((a, b) => (a === '' ? 1 : b === '' ? -1 : a.localeCompare(b)));
    for (const k of keys) out.push({ key: view.group_by + ':' + k, title: k || 'Other', items: rest.filter((c) => keyOf(c) === k).sort(byName) });
    return { out, vis };
  }

  // The toolbar is built once; drawBar only updates it, so the search field keeps the focus while typing.
  const segs = {}, favCb = h('input', { type: 'checkbox' }), countEl = h('span', { class: 'dim', id: 'ccount' });
  const colsBtn = h('button', { class: 'btn ccols', title: 'Columns (c)', on: { click: (e) => { e.stopPropagation(); toggleCols(); } } });
  let toolsKey = '';
  function buildBar() {
    const seg = (val, label) => (segs[val] = h('button', { class: 'segb', on: { click: () => { view.group_by = val; saveView(); draw(); } } }, label));
    favCb.addEventListener('change', () => { view.fav_first = favCb.checked; saveView(); draw(); });
    bar.append(h('label', { class: 'csearch' }, A.icon('search'), searchIn, h('kbd', {}, '/')), toolSel,
      h('span', { class: 'dim' }, 'Group by'), h('span', { class: 'seg' }, seg('group', 'Group'), seg('registry', 'Registry'), seg('none', 'None')),
      h('label', { class: 'cfav' }, favCb, ' ★ first'), h('span', { class: 'spacer' }), countEl, colsBtn);
  }
  function drawBar() {
    const tools = C.allTools(cat);
    if (tools.join('\n') !== toolsKey) {
      toolsKey = tools.join('\n');
      A.clear(toolSel).append(h('option', { value: '' }, 'Tool: any'), tools.map((t) => h('option', { value: t, selected: t === tool }, 'Tool: ' + t)));
    }
    for (const [k, b] of Object.entries(segs)) b.classList.toggle('on', view.group_by === k);
    favCb.checked = view.fav_first;
    const nh = view.hidden.length;
    colsBtn.classList.toggle('on', nh > 0);
    A.clear(colsBtn).append(A.icon('columns'), ' Columns' + (nh ? ' ' + (5 - nh) + '/5' : '') + ' ▾');
  }

  function toggleCols() {
    if (colsPop) { closeCols(); return; }
    const b = A.$('.ccols').getBoundingClientRect();
    const hid = hidden();
    const p = h('div', { class: 'colpop', style: 'top:' + (b.bottom + 4) + 'px;right:' + Math.max(8, innerWidth - b.right) + 'px', on: { click: (e) => e.stopPropagation() } },
      h('div', { class: 'sect' }, 'Columns'),
      h('label', { class: 'dis' }, h('input', { type: 'checkbox', checked: true, disabled: true }), ' Image', h('span', { class: 'dim r' }, 'always shown')),
      C.COLS.map(([k, l]) => {
        const auto = k === 'registry' && view.group_by === 'registry';
        return h('label', { class: auto ? 'dis' : '' }, h('input', { type: 'checkbox', checked: !hid.has(k), disabled: auto, on: { change: (e) => {
          view.hidden = e.target.checked ? view.hidden.filter((x) => x !== k) : [...view.hidden, k];
          saveView(); draw(); closeCols(); toggleCols();
        } } }), ' ' + l, auto ? h('span', { class: 'dim r' }, 'hidden while grouped by registry') : null);
      }),
      h('div', { class: 'cpfoot' }, h('a', { href: '#', on: { click: (e) => { e.preventDefault(); view.hidden = []; saveView(); draw(); closeCols(); toggleCols(); } } }, 'Reset to default'), h('span', { class: 'dim' }, 'saved to your profile')));
    document.body.append(p);
    colsPop = p;
    setTimeout(() => document.addEventListener('click', closeCols, { once: true }), 0);
  }
  function closeCols() { if (colsPop) { colsPop.remove(); colsPop = null; } }

  function draw() {
    drawBar();
    const hid = hidden();
    const { out, vis } = sections();
    const favN = cat.filter((c) => c.favourite).length;
    countEl.textContent = (vis.length === cat.length ? cat.length + ' image' + (cat.length === 1 ? '' : 's') : vis.length + ' of ' + cat.length + ' images') + (favN ? ' · ' + favN + ' favourite' + (favN === 1 ? '' : 's') : '');
    A.clear(wrap);
    if (!cat.length) { wrap.append(h('div', { class: 'cempty' }, h('b', {}, 'No images are approved for you yet.'), h('p', { class: 'dim' }, 'Ask an Airlock admin to add one.'))); return; }
    if (!vis.length) {
      wrap.append(h('div', { class: 'cempty' }, h('b', {}, q ? 'No images match "' + q + '"' + (tool ? ' with ' + tool : '') + '.' : 'No images with ' + tool + '.'),
        h('p', { class: 'dim' }, 'Searched names, descriptions and tools in ' + cat.length + ' images.'),
        h('button', { class: 'btn', on: { click: () => { q = ''; tool = ''; searchIn.value = ''; draw(); searchIn.focus(); } } }, q ? 'Clear search' : 'Clear filter')));
      return;
    }
    const sortHead = h('button', { class: 'sorth', title: 'Sort by name', on: { click: () => { view.sort = view.sort === 'asc' ? 'desc' : 'asc'; saveView(); draw(); } } },
      'Image ', h('span', { class: 'acc' }, view.sort === 'asc' ? '▲' : '▼'), h('span', { class: 'dim' }, view.sort === 'asc' ? ' A–Z' : ' Z–A'));
    const ncols = 3 + C.COLS.filter(([k]) => !hid.has(k)).length;
    const t = h('table', { class: 'ct' + (hid.has('description') ? ' nodesc' : '') }, C.colgroup(hid), h('thead', {}, h('tr', {}, C.headCells(hid, sortHead))));
    const order = [];
    for (const s of out) {
      const tb = h('tbody', {});
      if (s.title) {
        const shut = collapsed.has(s.key);
        tb.append(h('tr', { class: 'csec', on: { click: () => { shut ? collapsed.delete(s.key) : collapsed.add(s.key); draw(); } } },
          h('td', { colSpan: ncols }, (shut ? '▸ ' : '▾ ') + s.title, h('span', { class: 'dim' }, ' · ' + s.items.length))));
        if (shut) { t.append(tb); continue; }
      }
      for (const c of s.items) {
        order.push(c.name);
        tb.append(C.userRow(c, { hidden: hid, focused: c.name === focus, onStart: start, onFav: fav, onFocus: (x) => { focus = x.name; mark(); } }));
      }
      t.append(tb);
    }
    wrap.append(t);
    if (!order.includes(focus)) focus = order[0] || null;
    mark();
  }
  const rows = () => [...wrap.querySelectorAll('tr.crow')];
  function mark(scroll) {
    for (const r of rows()) r.classList.toggle('focus', r.dataset.name === focus);
    const r = rows().find((x) => x.dataset.name === focus);
    if (r && scroll) r.scrollIntoView({ block: 'nearest' });
  }
  const img = (name) => cat.find((c) => c.name === name);
  const start = (c) => C.startModal(c, { onFav: () => draw() });
  const fav = async (c) => { try { await C.toggleFavourite(c); draw(); } catch (e) { A.alert('Can\'t change favourites', A.errText(e)); } };

  searchIn.addEventListener('input', () => { q = searchIn.value.trim(); draw(); });
  searchIn.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') { if (searchIn.value) { searchIn.value = ''; q = ''; draw(); } else searchIn.blur(); e.preventDefault(); e.stopPropagation(); }
    else if (e.key === 'ArrowDown' || e.key === 'Enter') { searchIn.blur(); if (e.key === 'Enter' && focus) start(img(focus)); e.preventDefault(); }
  });
  toolSel.addEventListener('change', () => { tool = toolSel.value; draw(); });
  const move = (d) => {
    const names = rows().map((r) => r.dataset.name);
    if (!names.length) return;
    const i = names.indexOf(focus);
    focus = names[Math.max(0, Math.min(names.length - 1, i < 0 ? 0 : i + d))];
    mark(true);
  };
  A.letterKeys = { '/': () => searchIn.focus(), f: () => focus && fav(img(focus)), c: () => toggleCols(), j: () => move(1), k: () => move(-1) };
  document.addEventListener('keydown', (e) => {
    const t = e.target;
    if (A.$('.overlay') || (t && (t.tagName === 'INPUT' || t.tagName === 'SELECT' || t.tagName === 'TEXTAREA')) || e.ctrlKey || e.metaKey || e.altKey) return;
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { move(e.key === 'ArrowDown' ? 1 : -1); e.preventDefault(); }
    else if (e.key === 'Enter' && focus && img(focus)) { start(img(focus)); e.preventDefault(); }
    else if (e.key === 'Escape') closeCols();
  });

  async function load() {
    try { cat = await A.api('GET', '/catalogue'); } catch (e) { A.clear(root).append(h('p', { class: 'err', style: 'padding:20px' }, A.errText(e))); return; }
    draw();
  }

  let booted = false;
  A.onMe((me) => {
    if (booted) return;
    booted = true;
    view = Object.assign({}, DEFAULT, me.prefs.catalogue_view || {});
    view.hidden = (view.hidden || []).slice();
    buildBar();
    root.append(bar, wrap, h('div', { class: 'ckeys' }, h('kbd', {}, '/'), ' search · ', h('kbd', {}, '↑'), h('kbd', {}, '↓'), ' move · ', h('kbd', {}, 'Enter'), ' start… · ', h('kbd', {}, 'f'), ' favourite · ', h('kbd', {}, 'c'), ' columns'));
    load();
  });
  A.boot({ crumb: 'Image catalogue', poll: 15000 }).catch(() => {});
})();
