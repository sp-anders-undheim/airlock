/* Admin image catalogue and registries (UX §5, stage C5; mockups/web/image-catalogue APPROVED round 02 A):
   image table with filter chips, image page (discovered + approved tags, rules editor with dry run, metadata),
   discovered-tags inbox, activity, rule defaults per registry, add/edit image page, registries table + modal.
   API: work items 06 (registries) and 07 (catalogue). Uses A.adm from admin.js and A.cat from catalogue-ui.js. */
'use strict';
(function () {
  const A = window.Airlock, h = A.h, C = A.cat;
  const M = (A.admCat = {});
  const enc = encodeURIComponent;
  const adm = () => A.adm;
  const fail = (e) => adm().fail(e);
  const go = (hash) => { location.hash = hash; };
  const view = { q: '', chip: 'all', reg: '', group: '', inboxReg: '', sel: new Set() };

  // ---------------------------------------------------------------- shared bits
  const REG_STATUS = {
    ok: ['ok', 'OK'], auth_failed: ['err', '401 Unauthorized'], rate_limited: ['warn', 'Rate limited'], tls_error: ['err', 'TLS error'],
    unreachable: ['err', 'Unreachable'], not_found: ['err', 'Not found'], bad_response: ['err', 'Bad response'],
    credentials_unavailable: ['err', 'Credentials unreadable, re-enter'], unsupported: ['warn', 'Unsupported'], bad_config: ['err', 'Configuration error'],
  };
  M.regStatus = (st) => REG_STATUS[st] || (st ? ['err', st.replace(/_/g, ' ')] : ['dim', 'not tested']);
  const regBad = (r) => r.status && r.status !== 'ok';
  const CHECK_SHORT = { auth_failed: '✗ 401', rate_limited: '! 429', not_found: '✗ not found', tls_error: '✗ TLS', unreachable: '✗ down', credentials_unavailable: '✗ creds' };
  const checkCell = (im) => {
    if (!im.discovery) return h('span', { class: 'dim', title: 'Config image without rules: discovery off' }, 'off');
    if (im.check_error) return h('span', { class: im.check_error === 'rate_limited' ? 'warn' : 'err', title: 'Last check failed: ' + im.check_error }, CHECK_SHORT[im.check_error] || '✗ ' + im.check_error);
    return h('span', { class: 'dim' }, im.checked_at ? A.ago(im.checked_at) : 'not yet');
  };
  const code = (x) => h('code', { class: 'rc' }, x);
  const presetOf = (r) => (r.release_preset && r.release_preset !== 'custom' ? r.release_preset : 'custom');
  // "x.y + latest · keep 4 / 30 d" as in the mockup's rules column.
  M.ruleShort = function (r) {
    if (!r) return h('span', { class: 'dim' }, 'manual');
    const appr = [];
    if (r.auto_approve) appr.push(code(presetOf(r) === 'custom' ? r.release_pattern : presetOf(r)));
    (r.tracked || []).forEach((t) => appr.push(code(t)));
    const parts = [];
    if (appr.length) parts.push(appr.map((x, i) => [i ? ' + ' : '', x]));
    else parts.push(h('span', { class: 'dim' }, 'no auto-approve'));
    const dep = [];
    if (r.keep_newest) dep.push('keep ' + r.keep_newest);
    if (r.older_than_days) dep.push('> ' + r.older_than_days + ' d');
    if (dep.length) parts.push(h('span', { class: 'dim' }, ' · ' + dep.join(', ') + ' / ' + r.eol_days + ' d'));
    return h('span', {}, parts);
  };
  const metaCell = (im) => {
    if (im.metadata_source === 'overridden') return h('span', { class: 'mover', title: 'Overridden: ' + im.overrides.join(', ') }, '✎ ' + im.overrides.length + ' overridden');
    if (im.metadata_source === 'labels') return h('span', { class: 'mlab' }, h('span', { class: 'mdot' }), ' labels');
    return h('span', { class: 'dim' }, 'manual');
  };
  const access = (im) => (!im.approved ? h('span', { class: 'warn', title: 'Not approved: hidden from users' }, 'hidden') : im.roles.length ? h('span', { title: 'Only for these roles' }, im.roles.join(', ')) : h('span', { class: 'dim' }, 'everyone'));
  const depN = (im) => im.tags.filter((t) => t.state === 'approved' && t.deprecated && !t.end_of_life).length;
  const apprN = (im) => im.tags.filter((t) => t.state === 'approved').length;
  const robot = () => A.icon('robot', 'rob');
  const lockTag = () => h('span', { class: 'cfg', title: 'Defined in the config file. Change it there; the Core reloads it automatically.' }, A.icon('lock'), ' config');

  M.counts = async function () {
    const [d, r] = await Promise.all([A.api('GET', '/admin/discovered'), A.api('GET', '/admin/registries')]);
    M.discovered = d;
    M.regs = r;
    return { discovered: d.length, registry_problems: r.registries.filter(regBad).length };
  };

  function header(body, tab, n) {
    const rightBtns = h('span', { class: 'hbtns' },
      h('button', { class: 'btn', title: 'Discovery, digest checks and EOL cleanup for every image, in the background', on: { click: checkAll } }, A.icon('restart'), ' Check all now'),
      h('button', { class: 'btn primary', on: { click: () => go('#images/add') } }, A.icon('plus'), ' Add image'));
    body.append(h('div', { class: 'phead' }, h('h2', {}, 'Image catalogue'), rightBtns),
      h('div', { class: 'atabs' }, [['', 'Images' + (n !== undefined ? ' (' + n + ')' : '')], ['discovered', 'Discovered tags'], ['activity', 'Activity'], ['defaults', 'Rule defaults']].map(([k, l]) =>
        h('a', { href: '#images' + (k ? '/' + k : ''), class: tab === k ? 'active' : '' }, l, k === 'discovered' && M.discovered && M.discovered.length ? h('span', { class: 'nbadge inl' }, String(M.discovered.length)) : null))));
  }
  async function checkAll() {
    try { await A.api('POST', '/admin/images/check'); A.toast('chk', { kind: 'info', title: 'Checking all images', text: 'Discovery, digest checks and EOL cleanup run in the background. Reload in a minute to see the results.' }); }
    catch (e) { fail(e); }
  }
  function regBanner(body, regs, images) {
    for (const r of regs.filter(regBad)) {
      const [cls, txt] = M.regStatus(r.status);
      const n = images ? images.filter((i) => i.registry === r.key && i.discovery).length : r.images;
      body.append(h('div', { class: 'rbanner ' + cls }, h('b', {}, cls === 'warn' ? '!' : '✗'), ' ', h('b', { class: 'mono' }, r.key), ' answers ', h('b', {}, txt),
        r.checked_at ? ' since ' + A.time(r.checked_at) : '', n ? ' · tag checks paused for ' + n + ' image' + (n === 1 ? '' : 's') + '. Approved tags keep working.' : '',
        h('button', { class: 'btn sm', on: { click: () => { go('#registries'); setTimeout(() => M.openRegistry && M.openRegistry(r.key), 300); } } }, 'Registries ›')));
    }
  }

  // ---------------------------------------------------------------- router
  M.images = async function (body, sub) {
    if (!M.regs) await M.counts();
    if (sub[0] === 'add') return editPage(body, null);
    if (sub[0] === 'i' && sub[1] && sub[2] === 'edit') return editPage(body, sub[1]);
    if (sub[0] === 'i' && sub[1]) return imagePage(body, sub[1], sub[2] === 'rules');
    if (sub[0] === 'discovered') return inbox(body);
    if (sub[0] === 'activity') return activity(body);
    if (sub[0] === 'defaults') return ruleDefaults(body);
    return table(body);
  };

  // ---------------------------------------------------------------- image table
  async function table(body) {
    const list = await A.api('GET', '/admin/images');
    const regs = M.regs.registries;
    header(body, '', list.length);
    regBanner(body, regs, list);
    const chips = [['all', 'All', () => true], ['discovered', 'Discovered tags', (i) => i.discovered > 0], ['problems', 'Check problems', (i) => !!i.check_error],
      ['manual', 'Manual metadata', (i) => i.metadata_source === 'manual'], ['config', 'Config', (i) => i.managed_by === 'config']];
    const groups = [...new Set(list.map((i) => i.group).filter(Boolean))].sort();
    const qIn = h('input', { type: 'text', placeholder: 'Filter images, paths, tools…', value: view.q });
    const regSel = h('select', {}, h('option', { value: '' }, 'Registry: all'), regs.map((r) => h('option', { value: r.key, selected: view.reg === r.key }, 'Registry: ' + r.key)));
    const grpSel = h('select', {}, h('option', { value: '' }, 'Group: all'), groups.map((g) => h('option', { value: g, selected: view.group === g }, 'Group: ' + g)), h('option', { value: '-', selected: view.group === '-' }, 'Group: none'));
    const chipBox = h('span', { class: 'chipsbar' });
    const tb = h('tbody', {});
    const draw = () => {
      const q = view.q.toLowerCase();
      const base = list.filter((i) => (!view.reg || i.registry === view.reg) && (!view.group || (view.group === '-' ? !i.group : i.group === view.group)) &&
        (!q || i.name.includes(q) || i.path.toLowerCase().includes(q) || (i.description || '').toLowerCase().includes(q) || i.tools.some((t) => t.toLowerCase().includes(q))));
      A.clear(chipBox).append(chips.map(([k, l, f]) => h('button', { class: 'chipb' + (view.chip === k ? ' on' : ''), on: { click: () => { view.chip = k; draw(); } } },
        k === 'config' ? [A.icon('lock'), ' '] : null, l + ' ' + base.filter(f).length)));
      const rows = base.filter(chips.find((c) => c[0] === view.chip)[2]);
      A.clear(tb);
      for (const im of rows) {
        tb.append(h('tr', { class: 'click', on: { click: () => go('#images/i/' + im.name) } },
          h('td', {}, h('b', { class: 'mono' }, im.name), im.managed_by === 'config' ? [' ', lockTag()] : null),
          h('td', { class: 'mono dim' }, im.registry), h('td', { class: 'mono dim' }, im.path),
          h('td', {}, String(apprN(im)), depN(im) ? h('span', { class: 'warn' }, ' · ' + depN(im) + ' dep.') : null),
          h('td', {}, im.discovered ? h('span', { class: 'newb' }, im.discovered + ' new') : null),
          h('td', {}, M.ruleShort(im.rules)), h('td', {}, metaCell(im)), h('td', {}, access(im)),
          h('td', { class: 'r' }, im.sessions ? String(im.sessions) : ''), h('td', { class: 'r' }, checkCell(im))));
      }
      if (!rows.length) tb.append(h('tr', {}, h('td', { colSpan: 10, class: 'dim', style: 'text-align:center;padding:24px' }, list.length ? 'No images match the filter.' : 'No images yet. Add one with + Add image.')));
    };
    qIn.addEventListener('input', () => { view.q = qIn.value.trim(); draw(); });
    regSel.addEventListener('change', () => { view.reg = regSel.value; draw(); });
    grpSel.addEventListener('change', () => { view.group = grpSel.value; draw(); });
    body.append(h('div', { class: 'ftool' }, h('label', { class: 'csearch' }, A.icon('search'), qIn), regSel, grpSel, chipBox),
      h('div', { class: 'tablebox' }, h('table', { class: 't at' }, h('thead', {}, h('tr', {}, ['Image', 'Registry', 'Path', 'Tags', 'Discovered', 'Rules (approve · deprecate)', 'Metadata', 'Access', 'Sess.', 'Checked']
        .map((x, i) => h('th', { class: i >= 8 ? 'r' : '' }, x)))), tb)),
      h('div', { class: 'panel', style: 'margin-top:14px' }, adm().settingRow('catalogue.discovery_interval', 'Tag discovery interval', 'How often new tags are listed, e.g. 15m; 0 = off. Docker Hub: at most hourly.', 'duration', { placeholder: '15m' })));
    draw();
    qIn.focus();
  }

  // ---------------------------------------------------------------- rules editor (Q40/Q41), shared by images and registry defaults
  const PRESETS = ['x.y', 'x.y.z', 'YYYY.MM', 'custom'];
  M.planView = function (p, what) {
    const by = (a) => p.changes.filter((c) => c.action === a);
    const tags = (l) => l.map((x, i) => [i ? ' ' : '', h('code', {}, typeof x === 'string' ? x : x.tag)]);
    const lines = [h('b', {}, 'Dry run against the ' + p.total + ' tag' + (p.total === 1 ? '' : 's') + ' ' + (what || 'Airlock knows'))];
    if (p.stays_approved.length) lines.push(h('div', {}, h('span', { class: 'ok' }, '✓ stays approved '), tags(p.stays_approved)));
    if (by('approve').length) lines.push(h('div', {}, h('span', { class: 'ok' }, '+ would approve '), by('approve').map((c, i) => [i ? ' ' : '', h('code', {}, c.tag), h('span', { class: 'dim' }, ' (' + (c.by === 'tracked' ? 'tracked' : c.reason) + ')')])));
    if (by('deprecate').length) lines.push(h('div', {}, h('span', { class: 'warn' }, '! would deprecate '), by('deprecate').map((c, i) => [i ? ' ' : '', h('code', {}, c.tag), h('span', { class: 'dim' }, ' (EOL ' + c.eol + ')')])));
    if (p.already_deprecated.length) lines.push(h('div', {}, h('span', { class: 'dim' }, '· already deprecated '), tags(p.already_deprecated)));
    if (by('ignore').length) lines.push(h('div', {}, h('span', { class: 'dim' }, '− would ignore '), tags(by('ignore'))));
    if (by('unignore').length) lines.push(h('div', {}, h('span', { class: 'dim' }, '↺ back to discovered '), tags(by('unignore'))));
    lines.push(h('div', { class: 'dim' }, '· stays discovered ', p.stays_discovered.length ? tags(p.stays_discovered) : 'none', ' · ignored ' + p.ignored));
    if (!p.changes.length) lines.push(h('div', { class: 'dim' }, 'Saving changes no tags.'));
    return h('div', { class: 'dryrun' }, lines);
  };

  M.rulesEditor = function (o) {
    const r0 = Object.assign({ release_preset: 'x.y.z', release_pattern: '', auto_approve: false, tracked: ['latest'], ignore_pattern: '', keep_newest: 4, older_than_days: 0, eol_days: 30 }, o.rules || o.defaults || {});
    const dis = !!o.locked;
    const cb = (v) => h('input', { type: 'checkbox', checked: !!v, disabled: dis });
    const num = (v, w) => h('input', { type: 'number', value: v, min: 0, disabled: dis, style: 'width:' + (w || 64) + 'px' });
    const on = cb(o.rules || !o.allowNone);
    const aa = cb(r0.auto_approve);
    const pattern = h('input', { type: 'text', value: r0.release_pattern || (o.presets || {})[r0.release_preset] || '', disabled: dis, class: 'mono', style: 'width:200px' });
    const preset = h('select', { disabled: dis }, PRESETS.map((p) => h('option', { value: p, selected: presetOf(r0) === p }, 'Preset: ' + p)));
    const tracked = (r0.tracked || []).slice();
    const trOn = cb(tracked.length > 0);
    const trBox = h('span', { class: 'trchips' });
    const trIn = h('input', { type: 'text', placeholder: '+ tag', disabled: dis, class: 'mono', style: 'width:110px' });
    const ignore = h('input', { type: 'text', value: r0.ignore_pattern || '', disabled: dis, class: 'mono', style: 'width:200px', placeholder: 'e.g. ^sha-|^pr-' });
    const keepOn = cb(r0.keep_newest > 0), keep = num(r0.keep_newest || 4);
    const olderOn = cb(r0.older_than_days > 0), older = num(r0.older_than_days || 180, 74);
    const eol = num(r0.eol_days || 30);
    const err = h('div', { class: 'error-line' });
    const dry = h('div', {});
    const drawTracked = () => A.clear(trBox).append(tracked.map((t) => h('span', { class: 'trchip mono' }, t, dis ? null : h('button', { title: 'Remove', on: { click: () => { tracked.splice(tracked.indexOf(t), 1); drawTracked(); changed(); } } }, '×'))));
    const rules = () => (o.allowNone && !on.checked ? null : {
      release_preset: preset.value, release_pattern: pattern.value.trim(), auto_approve: aa.checked, tracked: trOn.checked ? tracked.slice() : [],
      ignore_pattern: ignore.value.trim(), keep_newest: keepOn.checked ? Number(keep.value) || 0 : 0, older_than_days: olderOn.checked ? Number(older.value) || 0 : 0, eol_days: Number(eol.value) || 30 });
    let timer = null, started = false;
    const changed = () => {
      body.classList.toggle('off', o.allowNone && !on.checked);
      if (o.onChange && started) o.onChange(rules());
      if (!o.dryRun) return;
      clearTimeout(timer);
      timer = setTimeout(async () => {
        try { const p = await o.dryRun(rules()); err.textContent = ''; A.clear(dry).append(M.planView(p, o.dryWhat)); } catch (e) { err.textContent = A.errText(e); A.clear(dry); }
      }, 350);
    };
    preset.addEventListener('change', () => { if (o.presets && o.presets[preset.value]) pattern.value = o.presets[preset.value]; changed(); });
    pattern.addEventListener('input', () => { const p = Object.keys(o.presets || {}).find((k) => o.presets[k] === pattern.value.trim()); preset.value = p || 'custom'; changed(); });
    trIn.addEventListener('keydown', (e) => {
      if (e.key !== 'Enter' && e.key !== ',') return;
      e.preventDefault();
      const v = trIn.value.trim();
      if (v && !tracked.includes(v)) { tracked.push(v); trOn.checked = true; drawTracked(); changed(); }
      trIn.value = '';
    });
    for (const el of [on, aa, trOn, ignore, keepOn, keep, olderOn, older, eol]) el.addEventListener(el.type === 'checkbox' ? 'change' : 'input', changed);
    drawTracked();
    const row = (label, ...c) => [h('div', { class: 'rl' }, label), h('div', { class: 'rv' }, c)];
    const body = h('div', { class: 'rgrid' },
      row('Auto-approve', h('label', {}, aa, ' Release tags matching'), pattern, preset, h('span', { class: 'dim', style: 'font-size:12px' }, 'presets: x.y · x.y.z · YYYY.MM · custom')),
      row('', h('label', {}, trOn, ' Track moving tags'), trBox, dis ? null : trIn),
      row('Ignore', ignore, h('span', { class: 'dim', style: 'font-size:12px' }, 'never listed as discovered (CI builds)')),
      row('Auto-deprecate', h('label', {}, keepOn, ' Keep the newest'), keep, h('span', {}, 'approved release tags')),
      row('', h('label', {}, olderOn, ' Also deprecate tags older than'), older, h('span', {}, 'days')),
      row('End of life', eol, h('span', {}, 'days after deprecation'), h('span', { class: 'dim', style: 'font-size:12px' }, '· tracked moving tags are never deprecated')),
      row('Sessions', h('span', { class: 'dim', style: 'font-size:12px' }, 'Sessions on a deprecated tag keep running and show ', h('span', { class: 'warn' }, '! deprecated'), '; Restart offers the newest tag. After end of life the tag can\'t start new sessions and its local image is removed when no session uses it.')));
    const save = h('button', { class: 'btn primary', disabled: dis, on: { click: async () => {
      save.disabled = true;
      try { await o.onSave(rules()); } catch (e) { err.textContent = A.errText(e); }
      save.disabled = dis;
    } } }, o.saveLabel || 'Save rules');
    const el = h('div', { class: 'panel reditor' + (dis ? ' locked' : '') + (o.embedded ? ' embedded' : '') },
      o.allowNone ? h('label', { class: 'rnone' }, on, ' This image has rules ', h('span', { class: 'dim' }, '(off = a manual image: new tags wait in Discovered)')) : null,
      dis ? h('div', { class: 'dim', style: 'margin-bottom:8px' }, lockTag(), ' ' + (o.lockedText || 'Set in the config file.')) : null,
      body, dry, err,
      o.embedded ? null : h('div', { class: 'rfoot' }, h('span', { class: 'dim', style: 'font-size:12px' }, o.note || ''), h('span', { class: 'spacer' }),
        o.extra || null, o.onCancel ? h('button', { class: 'btn', on: { click: o.onCancel } }, 'Cancel') : null, save));
    el.getRules = rules;
    changed();
    started = true;
    return el;
  };

  // Rules as sentences (image page, rule defaults).
  M.rulesText = function (r) {
    if (!r) return [h('div', { class: 'dim' }, 'No rules: a manual image. New tags wait in Discovered until you approve them.')];
    const pat = r.release_pattern;
    return [h('div', { class: 'kv2 rk' },
      h('span', { class: 'dim' }, 'Auto-approve'), h('span', {}, r.auto_approve ? ['release tags matching ', code(pat)] : h('span', { class: 'dim' }, 'release tags: off'),
        (r.tracked || []).length ? [' · track moving tags ', r.tracked.map((t, i) => [i ? ' ' : '', code(t)])] : null,
        r.ignore_pattern ? [' · ignore ', code(r.ignore_pattern)] : null),
      h('span', { class: 'dim' }, 'Auto-deprecate'), h('span', {}, r.keep_newest ? ['keep the newest ', h('b', {}, String(r.keep_newest)), ' release tags'] : h('span', { class: 'dim' }, 'off'),
        r.older_than_days ? ' · also older than ' + r.older_than_days + ' days' : null, ' · end of life ', h('b', {}, r.eol_days + ' days'), ' after deprecation'))];
  };

  // ---------------------------------------------------------------- image page
  async function imagePage(body, name, openRules) {
    let im;
    try { im = await A.api('GET', '/admin/images/' + enc(name)); } catch (e) {
      body.append(h('div', { class: 'crumbs2' }, h('a', { href: '#images' }, 'Image catalogue'), ' ›'), h('p', { class: 'err' }, A.errText(e)));
      return;
    }
    const ro = im.managed_by === 'config';
    const base = '/admin/images/' + enc(name);
    const reload = () => adm().render();
    const tagApi = async (t, action, tracked) => { try { await A.api('POST', base + '/tags/' + enc(t.tag) + '/' + action, tracked ? { tracked: true } : undefined); reload(); } catch (e) { fail(e); } };
    const saveTag = async (t, patch) => { try { await A.api('PUT', base + '/tags/' + enc(t.tag), Object.assign({ approved: true, deprecated: !!t.deprecated, eol: t.eol || '' }, patch)); reload(); } catch (e) { fail(e); } };
    const eolDays = (im.rules && im.rules.eol_days) || 30;
    const dateIn = (d) => h('input', { type: 'date', value: d });
    const plusDays = (n) => new Date(Date.now() + n * 86400000).toISOString().slice(0, 10);
    const eolModal = (t, deprecate) => {
      const d = dateIn(t.eol || plusDays(eolDays));
      A.modal({ title: (deprecate ? 'Deprecate ' : 'End of life · ') + name + ':' + t.tag, body: h('div', {},
        h('p', {}, deprecate ? 'Sessions on this tag keep running and show ! deprecated; Restart offers the newest tag.' : 'After this date the tag can\'t start new sessions; its local image is removed once no session uses it.'),
        h('label', { class: 'field' }, 'End of life'), d, h('p', { class: 'dim', style: 'font-size:12px;margin-top:8px' }, 'Your decision sticks: the auto-deprecate rule won\'t change it.')),
      buttons: [{ label: 'Cancel', link: true }, { label: deprecate ? 'Deprecate' : 'Save end of life', primary: true, onClick: () => saveTag(t, { deprecated: true, eol: d.value }) }] });
    };
    const roles = im.roles.length ? 'only ' + im.roles.join(', ') : 'everyone';
    body.append(h('div', { class: 'crumbs2' }, h('a', { href: '#images' }, 'Image catalogue'), ' ›'),
      h('div', { class: 'phead' }, h('h2', { class: 'mono' }, im.name), h('span', { class: 'mono dim' }, im.registry + ' / ' + im.path),
        h('span', { class: 'dim' }, [im.group, roles, im.sessions + ' session' + (im.sessions === 1 ? '' : 's')].filter(Boolean).join(' · ')), !im.approved ? h('span', { class: 'badge warn' }, 'hidden from users') : null,
        ro ? adm().lock() : null, h('span', { class: 'spacer' }),
        h('button', { class: 'btn', disabled: !im.discovery, title: im.discovery ? 'List tags, check digests and run the rules now' : 'Discovery is off for config images without rules', on: { click: async (e) => {
          e.currentTarget.disabled = true;
          try { const r = await A.api('POST', base + '/check'); A.toast('chk', { kind: r.error ? 'warn' : 'info', title: 'Checked ' + name, text: r.error ? 'Error: ' + r.error : r.registry_tags + ' tags in the registry · ' + (r.new || []).length + ' new' + (r.plan && r.plan.changes.length ? ' · ' + r.plan.changes.length + ' rule change(s)' : '') }); reload(); } catch (x) { fail(x); }
        } } }, A.icon('restart'), ' Check now'),
        h('button', { class: 'btn', disabled: ro, on: { click: () => go('#images/i/' + name + '/edit') } }, 'Edit…'),
        h('button', { class: 'btn', disabled: ro, title: 'Remove from the catalogue', on: { click: async () => {
          if (!(await A.confirm('Remove ' + name + ' from the catalogue?', ['Users can\'t start new sessions from it. Running sessions are not affected.', 'Its tags, rules and metadata are deleted.'], 'Remove', { danger: true }))) return;
          try { await A.api('DELETE', base); go('#images'); } catch (e) { fail(e); }
        } } }, A.icon('trash'))));
    const ignoredBox = h('span', {});
    const showIgnored = () => A.clear(ignoredBox).append(h('div', { class: 'mono dim', style: 'font-size:12px;margin-top:4px' }, im.ignored_tags.join(' ') + (im.ignored > im.ignored_tags.length ? ' …' : '')));
    body.append(h('div', { class: 'panel infobox' }, h('div', { class: 'kv2' },
      h('span', { class: 'dim' }, 'Pulls from'), h('span', { class: 'mono' }, im.repository + ':<tag>'),
      h('span', { class: 'dim' }, 'Last check'), h('span', {}, !im.discovery ? h('span', { class: 'dim' }, 'discovery off (config image without rules)') : im.checked_at ? [A.since(im.checked_at), ' · ' + im.registry_tags + ' tags in the registry',
        im.ignored ? [' (' + im.ignored + ' ignored', im.rules && im.rules.ignore_pattern ? [' by ', code(im.rules.ignore_pattern)] : null, ') ', h('a', { href: '#', on: { click: (e) => { e.preventDefault(); showIgnored(); } } }, 'show')] : null,
        im.check_error ? h('span', { class: 'err' }, ' · last check failed: ' + im.check_error) : null] : 'not checked yet', ignoredBox),
      h('span', { class: 'dim' }, 'Metadata'), h('span', {}, im.detected_from ? 'labels read from ' + im.detected_from + (im.detected_at ? ' · ' + A.since(im.detected_at) : '') : 'no labels read yet'),
      h('span', { class: 'dim' }, 'Added'), h('span', {}, (im.created_by ? 'by ' + im.created_by + ' · ' : '') + (im.created_at ? A.date(im.created_at) : '—')))));

    // discovered
    const disc = im.tags.filter((t) => t.state === 'discovered');
    if (disc.length) {
      const t = h('table', { class: 't' }, h('tr', {}, ['Tag', 'Version label', 'Pushed', 'Why it waits', ''].map((x) => h('th', {}, x))));
      for (const tg of disc) {
        const word = !/\d/.test(tg.tag);
        t.append(h('tr', {}, h('td', { class: 'mono' }, h('b', {}, tg.tag)), h('td', { class: 'mono dim' }, tg.version || '—'), h('td', {}, tg.published_at ? A.since(tg.published_at) : '—'),
          h('td', { class: 'dim' }, tg.wait_reason || ''),
          h('td', { class: 'r nowrap' }, ro ? h('span', { class: 'dim' }, 'read-only') : [
            word ? h('button', { class: 'btn sm primary', title: 'Approve and add it to the tracked moving tags', on: { click: () => tagApi(tg, 'approve', true) } }, 'Approve as tracked') : null, ' ',
            h('button', { class: 'btn sm' + (word ? '' : ' primary'), on: { click: () => tagApi(tg, 'approve') } }, 'Approve'), ' ',
            !word ? h('button', { class: 'btn sm', title: 'Approve and add it to the tracked moving tags', on: { click: () => tagApi(tg, 'approve', true) } }, 'as tracked') : null, ' ',
            h('button', { class: 'btn sm', on: { click: () => tagApi(tg, 'ignore') } }, 'Ignore')])));
      }
      body.append(h('h3', {}, 'Discovered, not approved ', h('span', { class: 'nbadge inl' }, String(disc.length))), h('div', { class: 'tablebox' }, t));
    }

    // approved
    const appr = im.tags.filter((t) => t.state === 'approved');
    const at = h('table', { class: 't' }, h('tr', {}, ['Tag', 'Version', 'Digest', 'Published', 'Status', 'How', 'Sessions', ''].map((x, i) => h('th', { class: i === 6 ? 'r' : '' }, x))));
    for (const tg of appr) {
      const auto = ['rule', 'tracked'].includes(tg.source) || tg.deprecated_source === 'rule';
      const st = tg.end_of_life ? h('span', { class: 'err' }, 'end of life · ' + tg.eol) : tg.deprecated ? h('span', { class: 'warn' }, 'deprecated' + (tg.eol ? ' · EOL ' + tg.eol : '')) : h('span', { class: 'ok' }, 'approved' + (tg.moving ? ' · moving' : ''));
      at.append(h('tr', { class: tg.end_of_life ? 'faded' : '' }, h('td', { class: 'mono' }, h('b', {}, tg.tag), tg.pinned ? [' ', h('span', { class: 'cfg', title: 'Pinned in the config file' }, A.icon('lock'))] : null),
        h('td', { class: 'mono dim' }, tg.version ? (tg.moving ? '→ ' : '') + tg.version : '—'), h('td', { class: 'mono dim', title: tg.digest || '' }, tg.digest ? A.short(tg.digest) + '…' : '—'),
        h('td', { class: 'nowrap' }, tg.published_at ? A.since(tg.published_at) : '—'), h('td', { class: 'nowrap' }, st),
        h('td', { class: 'how' }, auto ? robot() : null, ' ', tg.hint || '', tg.local_removed_at ? h('span', { class: 'dim' }, ' · local image removed ' + A.date(tg.local_removed_at)) : null),
        h('td', { class: 'r' }, tg.in_use ? String(tg.in_use) : ''),
        h('td', { class: 'r nowrap' }, ro ? null : [
          tg.end_of_life ? null : tg.deprecated ? [h('button', { class: 'btn sm', title: 'Undeprecate (sticks against the rule)', on: { click: () => saveTag(tg, { deprecated: false, eol: '' }) } }, 'Undeprecate'), ' ',
            h('button', { class: 'btn sm', on: { click: () => eolModal(tg, false) } }, 'EOL…')] : h('button', { class: 'btn sm', on: { click: () => eolModal(tg, true) } }, 'Deprecate…'), ' ',
          tg.end_of_life ? null : h('button', { class: 'btn sm', title: 'Unapprove: the tag becomes ignored so a rule doesn\'t approve it again', on: { click: () => saveTag(tg, { approved: false }) } }, 'Unapprove'), ' ',
          h('button', { class: 'btn sm', title: 'Delete the tag from the catalogue', on: { click: async () => {
            if (!(await A.confirm('Delete ' + name + ':' + tg.tag + '?', ['Running sessions are not affected. Discovery lists it again if it is still in the registry.'], 'Delete', { danger: true }))) return;
            try { await A.api('DELETE', base + '/tags/' + enc(tg.tag)); reload(); } catch (e) { fail(e); }
          } } }, '✕')])));
    }
    if (!appr.length) at.append(h('tr', {}, h('td', { colSpan: 8, class: 'dim' }, 'No approved tags: users can\'t start this image yet.')));
    const newTag = h('input', { type: 'text', placeholder: 'tag, e.g. 1.2', class: 'mono', style: 'width:140px' });
    body.append(h('h3', {}, 'Approved tags · ' + appr.length), h('div', { class: 'tablebox' }, at),
      ro ? null : h('div', { class: 'formrow', style: 'margin:8px 0 0;align-items:center' }, newTag,
        h('button', { class: 'btn sm', on: { click: () => newTag.value.trim() && saveTag({ tag: newTag.value.trim() }, { approved: true, deprecated: false, eol: '' }) } }, A.icon('plus'), ' Approve a tag by hand'),
        h('span', { class: 'dim', style: 'font-size:12px' }, 'for tags discovery hasn\'t listed yet')));

    // rules
    const rulesHead = h('h3', { id: 'rules' }, 'Rules');
    body.append(rulesHead);
    if (openRules) {
      const rv = await A.api('GET', base + '/rules');
      const defText = rv.defaults ? (rv.defaults_source === 'registry' ? im.registry + ' defaults' : 'built-in defaults') : 'none';
      body.append(M.rulesEditor({ rules: rv.rules, defaults: rv.defaults, presets: rv.presets, locked: rv.locked, allowNone: true, lockedText: 'Rules of config images are set in the config file (images[].rules).',
        dryRun: (r) => A.api('POST', base + '/rules/dry-run', { rules: r }), dryWhat: 'Airlock knows (' + im.registry_tags + ' in the registry)',
        note: 'Saved as audit event admin.image.rules_saved; saving applies exactly what the dry run shows. When the rules are turned on, they start from the ' + defText + '.',
        onCancel: () => go('#images/i/' + name),
        onSave: async (r) => {
          const res = await A.api('PUT', base + '/rules', { rules: r });
          const n = res.plan ? res.plan.changes.length : 0;
          A.toast('rules', { kind: 'info', title: 'Rules saved for ' + name, text: n ? n + ' tag change(s) applied.' : 'No tags changed.' });
          go('#images/i/' + name);
        } }));
      setTimeout(() => rulesHead.scrollIntoView({ block: 'start' }), 0);
    } else {
      body.append(h('div', { class: 'panel' }, M.rulesText(im.rules),
        h('div', { style: 'margin-top:10px' }, h('button', { class: 'btn sm', on: { click: () => go('#images/i/' + name + '/rules') } }, ro ? 'View rules' : 'Edit rules'))));
    }

    // metadata
    const det = im.detected || { labels: {} };
    const FIELDS = [['description', 'Description'], ['tools', 'Tools'], ['version', 'Version'], ['source_url', 'Source'], ['docs_url', 'Docs'], ['group', 'Group']];
    const val = (src, f) => (f === 'tools' ? (src.tools || []).join(', ') : src[f] || '');
    const mt = h('table', { class: 't' }, h('tr', {}, ['Field', 'Shown to users', 'Detected' + (im.detected_from ? ' (from ' + im.detected_from + ')' : ''), 'Label', 'State'].map((x) => h('th', {}, x))));
    for (const [f, l] of FIELDS) {
      const lbl = (det.labels || {})[f];
      const ov = im.overrides.includes(f);
      mt.append(h('tr', {}, h('td', { class: 'dim' }, l), h('td', {}, f === 'tools' ? C.chips(im.tools, 12) : val(im, f) || h('span', { class: 'dim' }, '—')),
        h('td', { class: 'dim' }, val(det, f) || '—'), h('td', { class: 'mono dim', style: 'font-size:12px' }, lbl || '—'),
        h('td', {}, ov ? h('span', { class: 'mover' }, '✎ overridden') : lbl ? h('span', { class: 'mlab' }, h('span', { class: 'mdot' }), ' detected') : val(im, f) ? h('span', { class: 'dim' }, 'manual') : h('span', { class: 'dim' }, '—'))));
    }
    body.append(h('h3', {}, 'Metadata'), h('div', { class: 'tablebox' }, mt), h('p', { class: 'dim', style: 'font-size:12px' }, 'An override sticks when later tags bring different labels. ', ro ? 'Config images: overrides come from the config file.' : h('a', { href: '#images/i/' + name + '/edit' }, 'Edit…')));
  }

  // ---------------------------------------------------------------- activity feed
  const ACT = {
    'image.tag_discovered': (d) => ['discovered ', tagList(d.tags), d.ignored ? h('span', { class: 'dim' }, ' · ' + d.ignored + ' ignored') : null],
    'image.tag_auto_approved': (d) => [h('span', { class: 'ok' }, 'approved '), h('b', { class: 'mono' }, d.tag)],
    'image.tag_auto_ignored': (d) => [h('span', { class: 'dim' }, 'ignored '), h('b', { class: 'mono' }, d.tag)],
    'image.tag_auto_unignored': (d) => ['back to discovered ', h('b', { class: 'mono' }, d.tag)],
    'image.tag_auto_deprecated': (d) => [h('span', { class: 'warn' }, 'deprecated '), h('b', { class: 'mono' }, d.tag), d.eol ? ' · EOL ' + d.eol : ''],
    'image.tag_moved': (d) => [h('b', { class: 'mono' }, d.tag), ' moved ', d.from_version || '?', ' → ', d.to_version || '?', d.prefetched ? ' · prefetched' : ''],
    'image.tag_eol': (d) => [h('span', { class: 'err' }, 'end of life '), h('b', { class: 'mono' }, d.tag)],
    'image.local_removed': (d) => ['local image of ', h('b', { class: 'mono' }, d.tag), ' removed'],
    'image.metadata_detected': (d) => ['metadata detected from ', h('b', { class: 'mono' }, d.from_tag || '?'), d.fields && d.fields.length ? h('span', { class: 'dim' }, ' · ' + d.fields.join(', ')) : null],
    'image.check_failed': (d) => [h('span', { class: 'err' }, 'check failed'), ' · ', d.kind || '', h('span', { class: 'dim' }, d.error ? ' · ' + d.error : '')],
  };
  function tagList(tags) {
    tags = tags || [];
    return [tags.slice(0, 6).map((t, i) => [i ? ' ' : '', h('b', { class: 'mono' }, t)]), tags.length > 6 ? ' +' + (tags.length - 6) : ''];
  }
  const actBy = (e) => {
    const d = e.data || {};
    if (e.type === 'image.tag_auto_approved') return [robot(), ' ', d.by === 'tracked' ? 'tracked moving tag' : ['rule ', code(d.reason || '')]];
    if (e.type === 'image.tag_auto_deprecated') return [robot(), ' rule ' + (d.reason || '')];
    if (e.type === 'image.tag_auto_ignored') return [robot(), ' ignore pattern'];
    if (e.type === 'image.tag_moved') return [robot(), ' digest check'];
    if (e.type === 'image.tag_eol' || e.type === 'image.local_removed') return [robot(), ' EOL cleanup'];
    return [robot(), ' ' + (d.trigger || 'discovery')];
  };
  function activityTable(list) {
    const t = h('table', { class: 't' }, h('tr', {}, ['When', 'Image', 'Change', 'By'].map((x) => h('th', {}, x))));
    for (const e of list) {
      const d = e.data || {};
      const f = ACT[e.type];
      t.append(h('tr', {}, h('td', { class: 'dim nowrap', title: A.date(e.ts) }, A.since(e.ts)), h('td', { class: 'mono' }, d.image ? h('a', { href: '#images/i/' + d.image }, d.image) : ''),
        h('td', {}, f ? f(d) : e.type), h('td', { class: 'dim how' }, actBy(e))));
    }
    if (!list.length) t.append(h('tr', {}, h('td', { colSpan: 4, class: 'dim' }, 'No automatic changes in this period.')));
    return h('div', { class: 'tablebox' }, t);
  }
  async function activity(body) {
    const list = await A.api('GET', '/admin/catalogue/activity?days=30');
    header(body, 'activity');
    body.append(h('p', { class: 'lead' }, 'Automatic catalogue changes of the last 30 days: discovery, rules, moved tags, end of life and cleanup. Every one is in the audit log too.'), activityTable(list));
  }

  // ---------------------------------------------------------------- discovered-tags inbox
  async function inbox(body) {
    const [list, act] = await Promise.all([A.api('GET', '/admin/discovered'), A.api('GET', '/admin/catalogue/activity?days=7')]);
    M.discovered = list;
    header(body, 'discovered');
    const regs = [...new Set(list.map((d) => d.registry))].sort();
    const key = (d) => d.image + ':' + d.tag;
    const sel = view.sel;
    for (const k of [...sel]) if (!list.some((d) => key(d) === k)) sel.delete(k);
    const rows = () => list.filter((d) => !view.inboxReg || d.registry === view.inboxReg);
    const bar = h('div', { class: 'ibar' });
    const tb = h('tbody', {});
    const bulk = async (action) => {
      const items = rows().filter((d) => sel.has(key(d)) && d.managed_by !== 'config').map((d) => ({ image: d.image, tag: d.tag }));
      if (!items.length) return;
      try {
        const r = await A.api('POST', '/admin/discovered/bulk', { action, items });
        sel.clear();
        if (r.failed && r.failed.length) A.alert('Some tags failed', r.failed.map((f) => f.image + ':' + f.tag + ': ' + f.error).join('\n'));
        adm().render();
      } catch (e) { fail(e); }
    };
    const one = async (d, action) => { try { await A.api('POST', '/admin/images/' + enc(d.image) + '/tags/' + enc(d.tag) + '/' + action); sel.delete(key(d)); adm().render(); } catch (e) { fail(e); } };
    const draw = () => {
      const vis = rows();
      const n = vis.filter((d) => sel.has(key(d))).length;
      const all = h('input', { type: 'checkbox', checked: vis.length > 0 && n === vis.length, on: { change: (e) => { vis.forEach((d) => (e.target.checked ? sel.add(key(d)) : sel.delete(key(d)))); draw(); } } });
      const regSel = h('select', {}, h('option', { value: '' }, 'Registry: all'), regs.map((r) => h('option', { value: r, selected: r === view.inboxReg }, 'Registry: ' + r)));
      regSel.addEventListener('change', () => { view.inboxReg = regSel.value; draw(); });
      A.clear(bar).append(h('label', {}, all, ' Select all'), h('span', { class: 'dim' }, n + ' selected'),
        h('button', { class: 'btn sm primary', disabled: !n, on: { click: () => bulk('approve') } }, 'Approve ' + (n || '')),
        h('button', { class: 'btn sm', disabled: !n, on: { click: () => bulk('ignore') } }, 'Ignore ' + (n || '')), h('span', { class: 'spacer' }), regSel);
      A.clear(tb);
      for (const d of vis) {
        const ro = d.managed_by === 'config';
        tb.append(h('tr', { class: sel.has(key(d)) ? 'selr' : '' }, h('td', {}, h('input', { type: 'checkbox', checked: sel.has(key(d)), disabled: ro, on: { change: (e) => { e.target.checked ? sel.add(key(d)) : sel.delete(key(d)); draw(); } } })),
          h('td', { class: 'mono' }, h('a', { href: '#images/i/' + d.image }, d.image), ro ? [' ', lockTag()] : null), h('td', { class: 'mono' }, h('b', {}, d.tag)),
          h('td', { class: 'mono dim' }, d.version || '—'), h('td', { class: 'nowrap' }, d.published_at ? A.since(d.published_at) : '—'), h('td', { class: 'dim' }, d.reason || ''),
          h('td', { class: 'r nowrap' }, ro ? h('span', { class: 'dim' }, 'read-only') : [h('button', { class: 'btn sm primary', on: { click: () => one(d, 'approve') } }, 'Approve'), ' ',
            h('button', { class: 'btn sm', on: { click: () => one(d, 'ignore') } }, 'Ignore')], ' ',
            h('button', { class: 'btn sm', on: { click: () => go('#images/i/' + d.image + '/rules') } }, 'Rules…'))));
      }
      if (!vis.length) tb.append(h('tr', {}, h('td', { colSpan: 7, class: 'aempty' }, A.icon('checkc'), h('b', {}, 'No discovered tags wait for a decision'))));
    };
    body.append(bar, h('div', { class: 'tablebox' }, h('table', { class: 't' }, h('thead', {}, h('tr', {}, ['', 'Image', 'Tag', 'Version label', 'Pushed', 'Why it waits', ''].map((x) => h('th', {}, x)))), tb)),
      h('h3', {}, 'Automatic changes · last 7 days'), activityTable(act.slice(0, 25)), act.length > 25 ? h('a', { href: '#images/activity' }, 'All ' + act.length + ' changes in Activity ›') : null);
    draw();
  }

  // ---------------------------------------------------------------- rule defaults per registry
  async function ruleDefaults(body) {
    header(body, 'defaults');
    body.append(h('p', { class: 'lead' }, 'New images start from their registry\'s rule defaults (Q40/Q41). Changing a default doesn\'t touch existing images. Defaults set in the config file (registry.registries[].rule_defaults) are read-only here.'));
    const regs = M.regs.registries;
    const views = await Promise.all(regs.map((r) => A.api('GET', '/admin/registries/' + enc(r.key) + '/rule-defaults').catch((e) => ({ error: A.errText(e) }))));
    regs.forEach((r, i) => {
      const v = views[i];
      const box = h('div', {});
      const show = () => {
        A.clear(box);
        if (v.error) { box.append(h('div', { class: 'panel err' }, v.error)); return; }
        box.append(h('div', { class: 'panel' }, h('div', { class: 'phead sm' }, h('b', { class: 'mono' }, r.key), h('span', { class: 'dim mono' }, r.ref_prefix),
          v.locked ? adm().lock() : h('span', { class: 'dim', style: 'font-size:12px' }, v.source === 'registry' ? 'set in the UI' : 'built-in defaults'), h('span', { class: 'spacer' }),
          v.locked ? null : h('button', { class: 'btn sm', on: { click: edit } }, 'Edit'),
          !v.locked && v.source === 'registry' ? h('button', { class: 'btn sm', title: 'Back to the built-in defaults', on: { click: reset } }, 'Reset to built-in') : null),
        M.rulesText(v.rules)));
      };
      const edit = () => {
        A.clear(box).append(h('div', { class: 'phead sm' }, h('b', { class: 'mono' }, r.key), h('span', { class: 'dim mono' }, r.ref_prefix)),
          M.rulesEditor({ rules: v.rules, presets: v.presets, saveLabel: 'Save defaults', note: 'Saved as an audit event. Existing images keep their rules.',
            onCancel: show, onSave: async (rules) => { Object.assign(v, await A.api('PUT', '/admin/registries/' + enc(r.key) + '/rule-defaults', { rules })); show(); } }));
      };
      const reset = async () => { try { Object.assign(v, await A.api('PUT', '/admin/registries/' + enc(r.key) + '/rule-defaults', { rules: null })); show(); } catch (e) { fail(e); } };
      show();
      body.append(box);
    });
    if (!regs.length) body.append(h('p', { class: 'dim' }, 'No registries yet.'));
  }

  // ---------------------------------------------------------------- add / edit image page
  const MFIELDS = [['description', 'Description', 'airlock.description'], ['tools', 'Tools', 'airlock.tools'], ['version', 'Version', 'airlock.version'],
    ['source_url', 'Source', 'org.opencontainers.image.source'], ['docs_url', 'Docs', 'org.opencontainers.image.documentation']];
  const PLACE = { description: 'One line users see in the catalogue (optional)', tools: 'comma-separated, e.g. curl, dig, tcpdump', version: 'optional', source_url: 'https://… (optional)', docs_url: 'https://… (optional)' };
  const fv = (src, f) => (f === 'tools' ? (src.tools || []).join(', ') : (src && src[f]) || '');
  const lastSeg = (p) => (p || '').replace(/\/+$/, '').split('/').pop().toLowerCase().replace(/[^a-z0-9-]/g, '-').replace(/^-+|-+$/g, '').slice(0, 32);

  async function editPage(body, name) {
    const isNew = !name;
    const [roles, list, im] = await Promise.all([A.api('GET', '/admin/roles'), A.api('GET', '/admin/images'), isNew ? null : A.api('GET', '/admin/images/' + enc(name))]);
    const regs = M.regs.registries;
    const back = () => go(isNew ? '#images' : '#images/i/' + name);
    body.append(h('div', { class: 'crumbs2' }, h('a', { href: '#images' }, 'Image catalogue'), ' ›', isNew ? null : [' ', h('a', { href: '#images/i/' + name }, name), ' ›']),
      h('div', { class: 'phead' }, h('h2', {}, isNew ? 'Add image' : ['Edit ', h('span', { class: 'mono' }, name)])));
    if (im && im.managed_by === 'config') { body.append(h('div', { class: 'panel' }, adm().lock(), ' This image is defined in the config file. Change it there.')); return; }
    if (!regs.length) { body.append(h('div', { class: 'panel' }, 'No registries yet. ', h('a', { href: '#registries' }, 'Add a registry'), ' first.')); return; }
    const st = {
      registry: im ? im.registry : (regs.find((r) => r.status === 'ok') || regs[0]).key, path: im ? im.path : '', name: im ? im.name : '', nameTouched: !!im,
      group: im ? im.group : '', roles: im ? im.roles.slice() : [], approved: im ? im.approved : true,
      det: im ? { detected: im.detected || { labels: {} }, tag: im.detected_from, tags: [] } : null, detErr: null, detecting: false,
      vals: {}, ov: new Set(im ? im.overrides : []), approve: null, presets: null, manual: new Map(), ignorePattern: '', refreshing: false, ruleErr: '',
    };
    for (const [f] of MFIELDS) st.vals[f] = im ? fv(im, f) : '';
    const reg = () => regs.find((r) => r.key === st.registry) || {};
    const labels = () => (st.det && st.det.detected && st.det.detected.labels) || {};
    const effective = (f) => (st.ov.has(f) || !labels()[f] ? st.vals[f] : fv(st.det.detected, f));
    const toolsOf = (s) => s.split(',').map((x) => x.trim()).filter(Boolean);

    // --- elements
    const preview = h('div', { class: 'panel pvbox' });
    const regSel = h('select', { class: 'mono', style: 'min-width:330px' }, regs.map((r) => h('option', { value: r.key, selected: r.key === st.registry }, r.key + '  ' + r.ref_prefix + (regBad(r) ? '  ✗ ' + M.regStatus(r.status)[1] : ''))));
    const pathIn = h('input', { type: 'text', class: 'mono', value: st.path, placeholder: 'e.g. airlock/ansible', autocomplete: 'off', style: 'width:330px' });
    const pathState = h('span', {});
    const sugg = h('div', { class: 'sugg hidden' });
    const nameIn = h('input', { type: 'text', class: 'mono', value: st.name, disabled: !isNew, maxLength: 32, style: 'width:200px' });
    const nameHint = h('span', { class: 'dim', style: 'font-size:12px' });
    const groups = [...new Set(list.map((i) => i.group).filter(Boolean))].sort();
    const grpIn = h('input', { type: 'text', value: st.group, list: 'grplist', placeholder: 'none', style: 'width:200px' });
    const pulls = h('div', { class: 'mono dim' });
    const srcMsg = h('div', {});
    const metaBox = h('div', {}), metaExtra = h('span', {});
    const tagsBox = h('div', {}), tagsExtra = h('span', {});
    const rulesBox = h('div', {}), rulesExtra = h('span', {});
    const regCard = h('div', { class: 'panel regcard' });
    const footMsg = h('span', { class: 'grow' }), footErr = h('span', { class: 'err' });
    const saveBtn = h('button', { class: 'btn primary', on: { click: save } }, isNew ? 'Add image' : 'Save');
    const apprBox = h('input', { type: 'checkbox', checked: st.approved });
    const everyone = h('input', { type: 'radio', name: 'acc', checked: !st.roles.length }), onlyRoles = h('input', { type: 'radio', name: 'acc', checked: st.roles.length > 0 });
    const roleBoxes = roles.map((r) => h('label', { class: 'rolecb' }, h('input', { type: 'checkbox', value: r.name, checked: st.roles.includes(r.name) }), ' ' + r.name));
    let rulesEd = null;

    const sec = (n, title, inner, extra, dis) => h('div', { class: 'asec' + (dis ? ' dis' : '') }, h('div', { class: 'ash' }, h('b', { class: 'num' }, String(n)), h('b', {}, title), h('span', { class: 'spacer' }), extra || null), h('div', { class: 'asb' }, inner));
    const blocked = () => !st.det || !!st.detErr || st.detecting;

    function drawPreview() {
      A.clear(preview).append(h('div', { class: 'pvh' }, h('span', { class: 'sect', style: 'margin:0' }, 'How users will see it'), h('span', { class: 'spacer' }), h('span', { class: 'dim', style: 'font-size:12px' }, 'one row in the user catalogue · default columns')));
      if (isNew && blocked()) { preview.append(h('div', { class: 'dim', style: 'padding:8px 12px' }, st.detecting ? 'Reading labels and tags…' : 'Pick a registry and a path that exists.')); return; }
      let tags;
      if (isNew) tags = (st.det.tags || []).filter((t) => st.approve.has(t.tag)).map((t) => ({ tag: t.tag, version: t.version, moving: t.moving, published_at: t.published_at, deprecated: !!t.deprecate }));
      else tags = im.tags.filter((t) => t.state === 'approved').map((t) => ({ tag: t.tag, version: t.version, moving: t.moving, published_at: t.published_at, deprecated: t.deprecated, end_of_life: t.end_of_life }));
      const c = { name: nameIn.value.trim() || '…', registry: st.registry, description: effective('description'), tools: toolsOf(effective('tools')), tags, favourite: false };
      const hid = new Set();
      preview.append(h('div', { class: 'cpage-cols' }, h('table', { class: 'ct' }, C.colgroup(hid), h('thead', {}, h('tr', {}, C.headCells(hid))), h('tbody', {}, C.userRow(c, { hidden: hid, onStart: () => {} })))));
    }
    function drawSource() {
      const r = reg();
      A.clear(pulls).append((r.ref_prefix || '') + (pathIn.value.trim() || '<path>') + ':<tag>');
      const n = nameIn.value.trim();
      nameHint.textContent = n ? 'shown as ' + n + ':<tag>' : 'from the last path segment';
      A.clear(pathState).append(st.detecting ? h('span', { class: 'spin' }) : st.det && !st.detErr && st.path && isNew ? h('span', { class: 'ok' }, '✓ found') : null);
      A.clear(srcMsg);
      const e = st.detErr;
      if (e) {
        const d = e.details || {};
        if (e.code === 'registry_auth_failed') {
          srcMsg.append(h('div', { class: 'ebox' }, h('b', { class: 'err' }, '✗ Authentication failed for ' + r.key + '.'), ' The registry answered ', h('span', { class: 'mono' }, '401 Unauthorized'),
            r.username ? [' for user ', h('span', { class: 'mono' }, r.username)] : null, ' (' + r.auth + ').',
            h('div', { class: 'ebtns' }, h('button', { class: 'btn sm', on: { click: () => { go('#registries'); setTimeout(() => M.openRegistry && M.openRegistry(r.key), 300); } } }, 'Fix credentials in Registries ›'),
              h('button', { class: 'btn sm', on: { click: detect } }, A.icon('restart'), ' Retry'))));
        } else if (e.code === 'path_not_found') {
          srcMsg.append(h('div', { class: 'ebox' }, h('b', { class: 'err' }, '✗ Not found: '), h('span', { class: 'mono' }, st.path), ' doesn\'t exist in ' + r.key + '.', st.didYouMean && st.didYouMean.length ? h('div', { style: 'margin-top:4px' }, 'Did you mean ',
            st.didYouMean.map((p, i) => [i ? ' or ' : '', h('a', { href: '#', class: 'mono', on: { click: (ev) => { ev.preventDefault(); pathIn.value = p; onPath(true); } } }, p)]), '?') : null));
        } else {
          srcMsg.append(h('div', { class: 'ebox' }, h('b', { class: 'err' }, '✗ ' + A.errText(e)), d.kind ? h('div', { class: 'dim' }, 'registry ' + (d.registry || r.key) + ': ' + d.kind) : null,
            h('div', { class: 'ebtns' }, h('button', { class: 'btn sm', on: { click: detect } }, A.icon('restart'), ' Retry'))));
        }
      } else if (!r.catalog) {
        srcMsg.append(h('div', { class: 'ibox' }, 'ℹ ' + r.key + ' has no catalogue API, so there are no path suggestions: type the full path' + (r.host === 'docker.io' || /docker\.io/.test(r.url) ? ' (library/… for official images). Anonymous access is rate-limited; tag checks use the API sparingly.' : '.')));
      }
      const [cls, txt] = M.regStatus(r.status);
      A.clear(regCard).append(h('div', { class: 'sect' }, 'Registry'), h('div', { class: 'kv2', style: 'grid-template-columns:80px 1fr' },
        h('span', { class: 'dim' }, 'Key'), h('span', { class: 'mono' }, r.key), h('span', { class: 'dim' }, 'URL'), h('span', { class: 'mono' }, r.ref_prefix),
        h('span', { class: 'dim' }, 'Auth'), h('span', {}, authName(r.auth), r.username ? [' · ', h('span', { class: 'mono' }, r.username)] : null),
        h('span', { class: 'dim' }, 'Catalogue'), h('span', {}, r.catalog ? h('span', {}, h('span', { class: 'ok' }, '✓'), ' /v2/_catalog') : h('span', { class: 'warn' }, '✗ not supported')),
        h('span', { class: 'dim' }, 'Status'), h('span', { class: cls }, '● ' + txt + (r.checked_at ? ' · ' + A.since(r.checked_at) : ''))));
    }
    function drawMeta() {
      A.clear(metaBox); A.clear(metaExtra);
      if (isNew && blocked()) { metaBox.append(h('div', { class: 'dim' }, st.detecting ? 'Reading the image config from the registry (no pull)…' : st.detErr ? 'Waiting for an image the registry can serve.' : 'Pick a path to read its labels and tags.')); return; }
      const lb = labels();
      const nDet = MFIELDS.filter(([f]) => lb[f]).length;
      if (st.det.tag || nDet) metaExtra.append(nDet ? h('span', { class: 'mlab' }, h('span', { class: 'mdot' }), ' ' + nDet + ' of ' + MFIELDS.length + ' fields detected') : h('span', { class: 'warn' }, 'nothing detected'));
      if (!nDet) metaBox.append(h('div', { class: 'wbox' }, h('b', { class: 'warn' }, 'Nothing detected. '), st.det.tag ? [h('span', { class: 'mono' }, st.path + ':' + st.det.tag), ' has no labels. '] : null, 'Fill in the fields by hand.'));
      const t = h('table', { class: 't meta' }, h('colgroup', {}, h('col', { style: 'width:100px' }), h('col', {}), h('col', { style: 'width:110px' }), h('col', { style: 'width:220px' }), h('col', { style: 'width:130px' })),
        h('tr', {}, ['Field', 'Value used', 'State', 'Label', ''].map((x) => h('th', {}, x))));
      for (const [f, l, defLabel] of MFIELDS) {
        const lbl = lb[f];
        const ov = st.ov.has(f);
        let valCell, state, act = null;
        const input = () => {
          const i = h('input', { type: 'text', value: st.vals[f], placeholder: PLACE[f], style: 'width:100%', class: f.endsWith('_url') ? 'mono' : '' });
          i.addEventListener('input', () => { st.vals[f] = i.value; drawPreview(); drawFoot(); });
          return i;
        };
        if (lbl && !ov) {
          valCell = f === 'tools' ? C.chips(st.det.detected.tools, 8) : h('span', { class: f.endsWith('_url') || f === 'version' ? 'mono' : '' }, fv(st.det.detected, f));
          state = h('span', { class: 'mlab' }, h('span', { class: 'mdot' }), ' detected');
          act = h('button', { class: 'btn sm', on: { click: () => { st.ov.add(f); if (!st.vals[f]) st.vals[f] = fv(st.det.detected, f); drawMeta(); drawPreview(); } } }, 'Override');
        } else if (lbl && ov) {
          valCell = [input(), h('div', { class: 'dim', style: 'font-size:12px' }, 'detected: "' + fv(st.det.detected, f) + '"')];
          state = h('span', { class: 'mover' }, '✎ overridden');
          act = h('button', { class: 'btn sm', on: { click: () => { st.ov.delete(f); drawMeta(); drawPreview(); drawFoot(); } } }, '↺ Use detected');
        } else {
          valCell = input();
          state = h('span', { class: 'dim' }, ov ? '✎ manual' : '— no label');
        }
        t.append(h('tr', {}, h('td', { class: 'dim' }, l), h('td', {}, valCell), h('td', {}, state), h('td', { class: 'mono dim', style: 'font-size:11.5px' }, lbl || defLabel), h('td', { class: 'r' }, act)));
      }
      metaBox.append(t, h('div', { class: 'dim', style: 'font-size:12px;margin-top:6px' }, st.det.tag ? ['Read from ', h('span', { class: 'mono' }, st.det.tag), st.det.platform ? ' · ' + st.det.platform : '', st.det.digest ? [' · ', h('span', { class: 'mono' }, A.short(st.det.digest) + '…')] : '', ' · no pull. '] : '',
        'An override sticks when later tags bring different labels.'));
    }
    // Tags card: a searchable scroll box; the controls are built once so typing keeps the focus.
    const tagQ = h('input', { type: 'text', placeholder: 'Search tags…', style: 'width:200px' });
    const tagSize = h('select', { title: 'Rows visible in the list' }, [10, 20, 50, 100].map((n) => h('option', { value: n }, 'Show ' + n + ' rows')));
    const tagInfo = h('div', { class: 'dim', style: 'font-size:12px;margin-bottom:6px' });
    const tagCount = h('span', { class: 'dim', style: 'font-size:12px' });
    const tagScroll = h('div', { class: 'tagscroll' });
    const tagTool = h('div', { class: 'rowf', style: 'margin-bottom:6px' }, h('label', { class: 'csearch', style: 'width:auto' }, A.icon('search'), tagQ), tagSize, tagCount);
    tagQ.addEventListener('input', () => drawTagRows());
    tagSize.addEventListener('change', () => drawTagRows());
    const tagMsg = h('div', { class: 'dim' });
    function drawTags() {
      A.clear(tagsExtra);
      const show = (els) => { if (els[0].parentNode !== tagsBox || tagsBox.childNodes.length !== els.length) { A.clear(tagsBox); tagsBox.append(els); } };
      if (!isNew) { tagMsg.textContent = ''; tagMsg.append('Approve, deprecate and ignore tags on the ', h('a', { href: '#images/i/' + name }, 'image page'), '.'); show([tagMsg]); return; }
      if (blocked()) { tagMsg.textContent = st.detecting ? 'Listing tags…' : st.detErr ? 'Waiting for an image the registry can serve.' : 'Pick a path to read its labels and tags.'; show([tagMsg]); return; }
      const d = st.det;
      const vis = d.tags.filter((t) => t.result !== 'ignored');
      const ign = d.ignored + (d.tags.length - vis.length);
      tagsExtra.append(st.refreshing ? h('span', { class: 'dim' }, h('span', { class: 'spin' }), 'updating the tag list · ') : null, st.ruleErr ? h('span', { class: 'err' }, st.ruleErr + ' · ') : null,
        h('span', { class: 'dim' }, st.approve.size + ' to approve'));
      A.clear(tagInfo).append(d.tags_total + ' tag' + (d.tags_total === 1 ? '' : 's') + ' found', ign ? [' · ' + ign + ' hidden by the ignore pattern ', st.ignorePattern ? code(st.ignorePattern) : null] : null, ' · ticked = approved when you add the image');
      show([tagInfo, tagTool, tagScroll]);
      drawTagRows();
    }
    function drawTagRows() {
      if (!st.det) return;
      const q = tagQ.value.trim().toLowerCase();
      const vis = st.det.tags.filter((t) => t.result !== 'ignored');
      const rows = q ? vis.filter((t) => t.tag.toLowerCase().includes(q)) : vis;
      tagCount.textContent = (q ? rows.length + ' of ' : '') + vis.length + ' tag' + (vis.length === 1 ? '' : 's');
      tagScroll.style.maxHeight = (Number(tagSize.value) * 31 + 34) + 'px';
      const t = h('table', { class: 't' }, h('thead', {}, h('tr', {}, ['', 'Tag', 'Version', 'Rule result'].map((x) => h('th', {}, x)))));
      const tb = h('tbody', {});
      for (const tg of rows) {
        const cb = h('input', { type: 'checkbox', checked: st.approve.has(tg.tag), on: { change: (e) => {
          st.manual.set(tg.tag, e.target.checked); e.target.checked ? st.approve.add(tg.tag) : st.approve.delete(tg.tag);
          A.clear(tagsExtra).append(h('span', { class: 'dim' }, st.approve.size + ' to approve')); drawPreview(); drawFoot();
        } } });
        tb.append(h('tr', {}, h('td', { style: 'width:26px' }, cb), h('td', { class: 'mono' }, h('b', {}, tg.tag)), h('td', { class: 'mono dim' }, tg.moving ? (tg.version ? '→ ' + tg.version : 'moving') : tg.version || '—'),
          h('td', { class: 'dim' }, tg.reason || tg.result, tg.deprecate ? h('span', { class: 'warn' }, ' · would be deprecated at once') : null)));
      }
      if (!rows.length) tb.append(h('tr', {}, h('td', { colSpan: 4, class: 'dim' }, q ? 'No tags match "' + q + '".' : 'No tags (all ignored?).')));
      t.append(tb);
      A.clear(tagScroll).append(t);
      if (vis.length >= 10 && !q) tagScroll.append(h('div', { class: 'dim', style: 'font-size:12px;padding:4px 8px' }, 'Versions and push times are read for the first tags only; discovery fills in the rest.'));
    }
    // Rule results in the browser, the same way the Core evaluates a new image (catalogue.Evaluate): ignore pattern
    // (searched, never for tracked tags) → tracked → release pattern (anchored) → keep newest N / older than X days.
    function classify(r) {
      st.ruleErr = '';
      const d = st.det;
      let rel = null, ign = null;
      if (r) {
        try { rel = new RegExp('^(?:' + (r.release_pattern || '(?!)') + ')$'); ign = r.ignore_pattern ? new RegExp(r.ignore_pattern) : null; }
        catch (e) { st.ruleErr = 'pattern not valid here: ' + e.message; return false; }
      }
      const tracked = new Set(r ? r.tracked || [] : []);
      for (const t of d.tags) {
        t.moving = tracked.has(t.tag); t.deprecate = false;
        if (!r) { t.result = 'discovered'; t.reason = 'no auto-approve rule (manual image)'; continue; }
        const isRel = rel.test(t.tag);
        if (!t.moving && ign && ign.test(t.tag)) { t.result = 'ignored'; t.reason = 'ignore pattern'; }
        else if (t.moving) { t.result = 'approve'; t.reason = 'tracked moving tag'; }
        else if (r.auto_approve && isRel) { t.result = 'approve'; t.reason = 'matches ' + r.release_pattern; }
        else { t.result = 'discovered'; t.reason = !r.auto_approve ? (isRel ? 'auto-approve is off' : 'auto-approve is off; doesn\'t match ' + r.release_pattern) : 'doesn\'t match ' + r.release_pattern; }
        t.release = isRel;
      }
      if (r) {
        const cands = d.tags.filter((t) => t.result === 'approve' && !t.moving && t.release && t.published_at);
        cands.forEach((t, i) => { if (r.keep_newest > 0 && i >= r.keep_newest) t.deprecate = true; });
        if (r.older_than_days > 0) {
          const limit = Date.now() - r.older_than_days * 86400000;
          cands.forEach((t, i) => { if (i > 0 && new Date(t.published_at).getTime() < limit) t.deprecate = true; });
        }
      }
      st.approve = new Set(d.tags.filter((t) => (st.manual.has(t.tag) ? st.manual.get(t.tag) : t.result === 'approve' && !t.deprecate) && t.result !== 'ignored').map((t) => t.tag));
      return true;
    }
    function onRules(r) {
      const ok = classify(r);
      const ign = r ? r.ignore_pattern || '' : '';
      // Tags hidden by the old ignore pattern were never listed: fetch the list again (quietly) when it changes.
      if (r && (!ok || ign !== st.ignorePattern)) { clearTimeout(st.rt); st.rt = setTimeout(() => refreshTags(r), 800); }
      drawTags(); drawPreview(); drawFoot();
    }
    async function refreshTags(r) {
      const seq = ++detSeq;
      st.refreshing = true; drawTags();
      try {
        const d = await A.api('POST', '/admin/images/detect', { registry: st.registry, path: st.path, rules: r });
        if (seq !== detSeq) return;
        st.det = Object.assign(d, { rules: st.det.rules, rules_source: st.det.rules_source });
        st.ignorePattern = r ? r.ignore_pattern || '' : '';
        if (!classify(r)) st.approve = new Set(d.tags.filter((t) => t.result === 'approve' && !t.deprecate).map((t) => t.tag));
      } catch (e) { st.ruleErr = A.errText(e); }
      st.refreshing = false;
      drawTags(); drawPreview(); drawFoot();
    }
    function drawRules() {
      A.clear(rulesExtra);
      if (!isNew) { A.clear(rulesBox).append(h('div', { class: 'dim' }, 'Edit the rules on the ', h('a', { href: '#images/i/' + name + '/rules' }, 'image page'), ' (with a dry run).')); return; }
      if (blocked()) { A.clear(rulesBox).append(h('div', { class: 'dim' }, st.detecting ? 'Reading the registry defaults…' : 'Pick a path first.')); return; }
      if (!rulesEd) rulesEd = M.rulesEditor({ rules: st.det.rules, presets: st.presets, allowNone: true, embedded: true, onChange: onRules });
      rulesExtra.append(h('span', { class: 'dim' }, st.det.rules_source === 'registry' ? 'pre-filled from ' + st.registry + ' defaults' : st.det.rules_source === 'builtin' ? 'pre-filled from the built-in defaults' : ''));
      if (rulesEd.parentNode !== rulesBox) A.clear(rulesBox).append(rulesEd);
    }
    function drawFoot() {
      A.clear(footMsg);
      const n = nameIn.value.trim();
      if (isNew && !blocked()) footMsg.append('Adds ', h('b', { class: 'mono' }, n || '…'), ' with ' + st.approve.size + ' approved tag' + (st.approve.size === 1 ? '' : 's') + ' · audited as ', h('span', { class: 'mono' }, 'admin.image.saved'));
      else if (!isNew) footMsg.append('Saves ', h('b', { class: 'mono' }, name), ' · audited as ', h('span', { class: 'mono' }, 'admin.image.saved'));
      saveBtn.disabled = (isNew && blocked()) || !n;
    }
    const drawAll = () => { drawPreview(); drawSource(); drawMeta(); drawTags(); drawRules(); drawFoot(); };

    // --- detection and suggestions
    let detSeq = 0;
    async function detect() {
      const path = pathIn.value.trim();
      st.path = path;
      if (!path) { st.det = isNew ? null : st.det; st.detErr = null; drawAll(); return; }
      const seq = ++detSeq;
      st.detecting = true; st.detErr = null; st.ruleErr = ''; st.refreshing = false;
      rulesEd = null;
      st.manual = new Map();
      tagQ.value = '';
      drawAll();
      try {
        const d = await A.api('POST', '/admin/images/detect', { registry: st.registry, path });
        if (seq !== detSeq) return;
        if (!st.presets) st.presets = (await A.api('GET', '/admin/registries/' + enc(st.registry) + '/rule-defaults').catch(() => ({}))).presets || {};
        st.det = d;
        st.approve = new Set(d.tags.filter((t) => t.result === 'approve' && !t.deprecate).map((t) => t.tag));
        st.ignorePattern = d.rules ? d.rules.ignore_pattern || '' : '';
        if (d.existing && isNew) st.detErr = { error: 'This path is already in the catalogue as ' + d.existing + '.', code: 'exists' };
      } catch (e) {
        if (seq !== detSeq) return;
        st.det = isNew ? null : st.det;
        st.detErr = e;
        st.didYouMean = null;
        if (e.code === 'path_not_found' && reg().catalog) {
          const s = await A.api('GET', '/admin/registries/' + enc(st.registry) + '/catalog?q=' + enc(lastSeg(path).slice(0, 3))).catch(() => null);
          st.didYouMean = s && s.paths ? s.paths.filter((p) => p !== path).slice(0, 2) : null;
        }
      }
      st.detecting = false;
      drawAll();
    }
    let pt = null, sq = 0;
    function onPath(now) {
      if (isNew && !st.nameTouched) nameIn.value = lastSeg(pathIn.value);
      drawSource(); drawFoot();
      clearTimeout(pt);
      if (now === true) { sugg.classList.add('hidden'); detect(); return; }
      pt = setTimeout(detect, 900);
      suggest();
    }
    async function suggest() {
      const r = reg();
      if (!r.catalog) { sugg.classList.add('hidden'); return; }
      const q = pathIn.value.trim();
      const seq = ++sq;
      let s;
      try { s = await A.api('GET', '/admin/registries/' + enc(r.key) + '/catalog?q=' + enc(q)); } catch (e) { sugg.classList.add('hidden'); return; }
      if (seq !== sq || document.activeElement !== pathIn) return;
      if (!s.supported || !s.paths.length) { sugg.classList.add('hidden'); return; }
      const inCat = (p) => list.find((i) => i.registry === r.key && i.path === p);
      A.clear(sugg).append(h('div', { class: 'sect' }, 'Repositories in ' + r.key + (q ? ' matching "' + q + '"' : '') + ' · ' + s.paths.length + (s.paths.length >= 50 ? '+' : '')),
        s.paths.slice(0, 12).map((p) => {
          const ex = inCat(p);
          return h('div', { class: 'di', on: { mousedown: (e) => { e.preventDefault(); pathIn.value = p; onPath(true); } } }, h('span', { class: 'mono' }, hl(p, q)), h('span', { class: 'spacer' }),
            ex ? h('span', { class: 'cfg' }, 'in catalogue as ' + ex.name) : null);
        }), h('div', { class: 'dim', style: 'font-size:11.5px;padding:4px 10px 0' }, 'From the registry\'s catalogue API (/v2/_catalog)'));
      sugg.classList.remove('hidden');
    }
    const hl = (p, q) => { const i = q ? p.indexOf(q) : -1; return i < 0 ? p : [p.slice(0, i), h('b', {}, q), p.slice(i + q.length)]; };
    pathIn.addEventListener('input', () => onPath());
    pathIn.addEventListener('focus', () => suggest());
    pathIn.addEventListener('blur', () => setTimeout(() => sugg.classList.add('hidden'), 150));
    pathIn.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); onPath(true); } else if (e.key === 'Escape') sugg.classList.add('hidden'); });
    regSel.addEventListener('change', () => { st.registry = regSel.value; st.presets = null; if (pathIn.value.trim()) onPath(true); else drawAll(); });
    nameIn.addEventListener('input', () => { st.nameTouched = true; drawPreview(); drawSource(); drawFoot(); });
    const syncRoles = () => { roleBoxes.forEach((l) => { l.querySelector('input').disabled = everyone.checked; }); };
    everyone.addEventListener('change', syncRoles); onlyRoles.addEventListener('change', syncRoles); syncRoles();

    async function save() {
      footErr.textContent = '';
      const lb = labels();
      const ov = MFIELDS.map(([f]) => f).filter((f) => st.ov.has(f) || (!lb[f] && st.vals[f].trim()));
      const g = grpIn.value.trim();
      const detGroup = (st.det && st.det.detected && st.det.detected.group) || '';
      if (g !== detGroup && (g || st.ov.has('group'))) ov.push('group');
      const b = { name: nameIn.value.trim(), registry: st.registry, path: pathIn.value.trim(), approved: apprBox.checked, overrides: ov, group: g,
        roles: onlyRoles.checked ? roleBoxes.map((l) => l.querySelector('input')).filter((i) => i.checked).map((i) => i.value) : [] };
      for (const [f] of MFIELDS) b[f] = f === 'tools' ? toolsOf(effective(f)) : effective(f).trim();
      if (isNew) { b.approve_tags = [...st.approve]; if (rulesEd) b.rules = rulesEd.getRules(); }
      saveBtn.disabled = true;
      saveBtn.textContent = isNew ? 'Adding… (first discovery)' : 'Saving…';
      try {
        await A.api(isNew ? 'POST' : 'PUT', isNew ? '/admin/images' : '/admin/images/' + enc(name), b);
        go('#images/i/' + b.name);
      } catch (e) {
        footErr.textContent = A.errText(e);
        saveBtn.textContent = isNew ? 'Add image' : 'Save';
        saveBtn.disabled = false;
      }
    }

    body.append(preview, h('div', { class: 'layout2' }, h('div', {},
      sec(1, 'Source', [h('div', { class: 'fgrid' },
        h('label', {}, 'Registry'), h('div', {}, regSel),
        h('label', {}, 'Path'), h('div', { class: 'pathwrap' }, h('div', { class: 'rowf' }, pathIn, pathState), sugg),
        h('label', {}, 'Name for users'), h('div', { class: 'rowf' }, nameIn, nameHint),
        h('label', {}, 'Group'), h('div', { class: 'rowf' }, grpIn, h('datalist', { id: 'grplist' }, groups.map((g) => h('option', { value: g }))), h('span', { class: 'dim', style: 'font-size:12px' }, 'users can group the catalogue by it')),
        h('label', {}, 'Pulls from'), pulls), srcMsg]),
      sec(2, 'Metadata', metaBox, metaExtra),
      sec(3, 'Tags', tagsBox, tagsExtra),
      sec(4, 'Rules', rulesBox, rulesExtra),
      sec(5, 'Access', h('div', {}, h('div', { class: 'rowf' }, h('label', {}, everyone, ' Everyone'), h('label', {}, onlyRoles, ' Only roles:'), roleBoxes),
        h('label', { style: 'display:block;margin-top:8px' }, apprBox, ' Approved ', h('span', { class: 'dim' }, '(untick to hide the image from users without removing it)')))),
      h('div', { class: 'footbar' }, footMsg, footErr, h('button', { class: 'btn', on: { click: back } }, 'Cancel'), saveBtn)),
    h('div', {}, regCard)));
    drawAll();
    if (isNew) pathIn.focus();
    else if (st.path) detect();
  }
  const authName = (a) => ({ anonymous: 'Anonymous', basic: 'Basic', token: 'Token flow' }[a] || a || '—');
  M.authName = authName;

  // ---------------------------------------------------------------- registries (C1; one modal for add / edit / view)
  M.registries = async function (body) {
    await M.counts();
    const rv = M.regs, regs = rv.registries;
    body.append(h('div', { class: 'phead' }, h('h2', {}, 'Registries'), h('span', { class: 'spacer' }),
      rv.ui_managed ? h('button', { class: 'btn primary', on: { click: () => M.openRegistry(null) } }, A.icon('plus'), ' Add registry') : null),
      h('p', { class: 'lead' }, rv.ui_managed ? ['Config file + UI (', h('code', {}, 'registry.ui_managed: true'), '). Config entries are read-only here.']
        : ['Config file only (', h('code', {}, 'registry.ui_managed: false'), '): every registry is read-only here. Add registries in airlock.jsonc.']));
    for (const r of regs.filter(regBad)) {
      const [cls, txt] = M.regStatus(r.status);
      const canEdit = rv.ui_managed && r.managed_by !== 'config';
      body.append(h('div', { class: 'rbanner ' + cls }, h('b', {}, cls === 'warn' ? '!' : '✗'), ' ', h('b', { class: 'mono' }, r.key), ': ' + txt.toLowerCase(), r.checked_at ? ' since ' + A.time(r.checked_at) : '',
        r.images ? ' · ' + r.images + ' image' + (r.images === 1 ? '' : 's') + ' can\'t be checked' : '',
        h('button', { class: 'btn sm', on: { click: () => M.openRegistry(r.key, r.status === 'auth_failed' || r.status === 'credentials_unavailable') } }, canEdit && /auth|cred/.test(r.status) ? 'Replace credentials…' : canEdit ? 'Edit…' : 'View…')));
    }
    const t = h('table', { class: 't at' }, h('thead', {}, h('tr', {}, ['Key', 'Base URL', 'Auth', 'Credentials', 'TLS', 'Images', 'Connection', ''].map((x, i) => h('th', { class: i === 5 ? 'r' : '' }, x)))));
    const tb = h('tbody', {});
    const hosts = [...new Set(regs.map((r) => r.host))];
    for (const host of hosts) {
      const rs = regs.filter((r) => r.host === host);
      if (rs.length > 1) tb.append(h('tr', { class: 'grp' }, h('td', { colSpan: 8 }, h('b', {}, host), ' · ' + rs.length + ' feeds · separate credentials per feed')));
      for (const r of rs) {
        const [cls, txt] = M.regStatus(r.status);
        const ui = r.managed_by !== 'config';
        const canEdit = rv.ui_managed && ui;
        const cred = r.auth === 'anonymous' ? h('span', { class: 'dim' }, '—') : [r.username ? h('div', { class: 'mono' }, r.username) : null,
          r.credential.set ? (r.credential.source === 'file' ? h('div', { class: 'dim', style: 'font-size:12px' }, 'file ', h('span', { class: 'mono' }, r.credential.file))
            : h('div', { style: 'font-size:12px' }, h('span', { class: 'ok' }, '● '), 'set · encrypted', canEdit ? [' · ', h('a', { href: '#', on: { click: (e) => { e.preventDefault(); M.openRegistry(r.key, true); } } }, 'Replace…')] : null))
            : h('div', { class: 'warn', style: 'font-size:12px' }, 'not set')];
        tb.append(h('tr', {}, h('td', {}, h('b', { class: 'mono' }, r.key), h('div', {}, ui ? h('span', { class: 'dim', style: 'font-size:12px' }, 'UI-managed') : adm().lock())),
          h('td', {}, h('div', { class: 'mono' }, r.ref_prefix), h('div', { class: 'dim', style: 'font-size:12px' }, r.catalog ? '_catalog ✓' : h('span', { class: 'warn' }, 'no _catalog'), r.allow_custom ? ' · custom paths' : '')),
          h('td', {}, authName(r.auth)), h('td', {}, cred),
          h('td', {}, r.ca === 'custom' ? [h('div', {}, A.icon('lock'), ' custom CA'), r.ca_file ? h('div', { class: 'mono dim', style: 'font-size:12px' }, r.ca_file) : null] : h('span', { class: 'dim' }, 'system')),
          h('td', { class: 'r' }, String(r.images)),
          h('td', {}, h('div', { class: cls }, '● ' + txt), r.checked_at ? h('div', { class: 'dim', style: 'font-size:12px' }, 'tested ' + A.since(r.checked_at)) : null),
          h('td', { class: 'r nowrap' }, h('button', { class: 'btn sm', on: { click: (e) => testReg(r.key, e.currentTarget) } }, 'Test'), ' ',
            h('button', { class: 'btn sm', on: { click: () => M.openRegistry(r.key) } }, canEdit ? 'Edit' : 'View'))));
      }
    }
    if (!regs.length) tb.append(h('tr', {}, h('td', { colSpan: 8, class: 'dim' }, 'No registries yet.')));
    t.append(tb);
    body.append(h('div', { class: 'tablebox' }, t));
  };
  async function testReg(key, btn) {
    if (btn) { btn.disabled = true; btn.textContent = 'Testing…'; }
    try { const r = await A.api('POST', '/admin/registries/' + enc(key) + '/test'); const [, txt] = M.regStatus(r.status); A.toast('regtest', { kind: r.status === 'ok' ? 'info' : 'err', title: key + ': ' + txt, text: r.status_detail || '' }); }
    catch (e) { fail(e); }
    adm().render();
  }

  // key: null = add. replace: open with the credential field ready to replace.
  M.openRegistry = async function (key, replace) {
    if (!M.regs) await M.counts();
    const uiOn = M.regs.ui_managed;
    let r = key ? await A.api('GET', '/admin/registries/' + enc(key)) : { key: '', url: 'https://', auth: 'anonymous', username: '', credential: { set: false }, ca: 'system', ca_pem: '', catalog: true, allow_custom: true, managed_by: 'ui', images: 0 };
    const isNew = !key;
    const ro = !uiOn || r.managed_by === 'config';
    const keyIn = h('input', { type: 'text', class: 'mono', value: r.key, disabled: !isNew, placeholder: 'e.g. proget-ops', style: 'width:200px' });
    const urlIn = h('input', { type: 'text', class: 'mono', value: r.url, disabled: ro, style: 'width:100%' });
    let auth = r.auth;
    const authSeg = h('span', { class: 'seg' });
    const authHint = h('div', { class: 'dim', style: 'font-size:12px;margin-top:4px' });
    const userIn = h('input', { type: 'text', class: 'mono', value: r.username, disabled: ro, autocomplete: 'off', style: 'width:240px' });
    const pwIn = h('input', { type: 'password', placeholder: 'password or token', disabled: ro, autocomplete: 'new-password', style: 'width:240px' });
    let replacing = isNew || !r.credential.set || !!replace, clearCred = false;
    const credBox = h('div', {});
    const sysCA = h('input', { type: 'radio', name: 'ca', checked: r.ca !== 'custom', disabled: ro }), custCA = h('input', { type: 'radio', name: 'ca', checked: r.ca === 'custom', disabled: ro });
    const caPem = h('textarea', { rows: 5, disabled: ro, placeholder: '-----BEGIN CERTIFICATE-----', style: 'width:100%' });
    caPem.value = r.ca_pem || '';
    const caBox = h('div', {});
    const catCb = h('input', { type: 'checkbox', checked: r.catalog, disabled: ro }), customCb = h('input', { type: 'checkbox', checked: r.allow_custom, disabled: ro });
    const testBox = h('div', {});
    const err = h('div', { class: 'error-line' });
    const AUTH_HINT = { anonymous: 'No credentials (e.g. Docker Hub public images; rate-limited).', basic: 'Username + password or token, sent as HTTP basic auth.',
      token: 'Bearer token from the registry\'s WWW-Authenticate realm, using the credentials below (Docker Hub, Harbor, JFrog, ProGet).' };
    const draw = () => {
      A.clear(authSeg).append(['anonymous', 'basic', 'token'].map((a) => h('button', { class: 'segb' + (auth === a ? ' on' : ''), disabled: ro, on: { click: () => { auth = a; draw(); } } }, authName(a))));
      authHint.textContent = AUTH_HINT[auth] || '';
      userRow.style.display = credRow.style.display = auth === 'anonymous' ? 'none' : '';
      A.clear(credBox);
      if (r.credential.source === 'file') credBox.append(h('span', {}, 'file ', h('span', { class: 'mono' }, r.credential.file)), h('span', { class: 'dim' }, ' · read by the Core on each use'));
      else if (ro) credBox.append(r.credential.set ? h('span', {}, h('span', { class: 'ok' }, '● '), 'set · never shown') : h('span', { class: 'dim' }, 'not set'));
      else if (!replacing) credBox.append(h('span', {}, h('span', { class: 'ok' }, '● '), 'set · never shown '), h('button', { class: 'btn sm', on: { click: () => { replacing = true; draw(); pwIn.focus(); } } }, 'Replace…'),
        ' ', h('button', { class: 'btn sm link', on: { click: () => { clearCred = true; replacing = true; draw(); } } }, 'Clear'));
      else credBox.append(pwIn, r.credential.set && !clearCred ? h('span', { class: 'dim', style: 'font-size:12px' }, ' empty = keep the current one') : null, clearCred ? h('span', { class: 'warn', style: 'font-size:12px' }, ' the stored credential is removed on save') : null);
      A.clear(caBox).append(h('div', { class: 'rowf' }, h('label', {}, sysCA, ' System CAs'), h('label', {}, custCA, ' Custom CA')),
        custCA.checked ? (r.ca_file ? h('div', { class: 'mono dim', style: 'margin-top:4px' }, A.icon('lock'), ' ' + r.ca_file) : caPem) : null,
        custCA.checked ? h('div', { class: 'dim', style: 'font-size:12px' }, 'The runtime that pulls must trust it too (DinD certs.d / containerd on the nodes).') : null);
      const [cls, txt] = M.regStatus(r.status);
      A.clear(testBox).append(h('div', { class: 'fgrid' }, h('label', {}, 'Last test'), h('div', {}, r.checked_at ? [h('span', { class: cls }, (r.status === 'ok' ? '✓ passed' : '✗ ' + txt)), ' ' + A.since(r.checked_at), r.status_detail ? h('div', { class: 'dim', style: 'font-size:12px' }, r.status_detail) : null] : h('span', { class: 'dim' }, isNew ? 'save first, then test' : 'not tested yet'))),
        r.test_log ? h('pre', { class: 'testlog' }, r.test_log) : null);
    };
    sysCA.addEventListener('change', draw); custCA.addEventListener('change', draw);
    const grow = (label, ...c) => h('div', { class: 'fgrow' }, h('label', {}, label), h('div', {}, c));
    const userRow = grow('Username', userIn), credRow = grow('Password / token', credBox);
    const form = h('div', { class: 'regform' },
      ro ? h('div', { class: 'ibox', style: 'margin-bottom:10px' }, r.managed_by === 'config' ? ['This registry is defined in the config file (', h('code', {}, 'airlock.jsonc'), '). Change it there; the Core reloads it automatically. Test connection still works.']
        : ['registry.ui_managed is off: registries are managed in the config file.']) : null,
      grow('Key', keyIn, isNew ? h('span', { class: 'dim', style: 'font-size:12px' }, ' lower-case letters, digits and -; can\'t change later') : h('span', { class: 'dim', style: 'font-size:12px' }, ' used by ' + r.images + ' image' + (r.images === 1 ? '' : 's') + ', can\'t change')),
      grow('Base URL', urlIn, h('div', { class: 'dim', style: 'font-size:12px' }, 'scheme, host and feed/project path, e.g. https://proget.example.com/docker-ops')),
      grow('Auth', authSeg, authHint), userRow, credRow,
      grow('TLS', caBox), grow('Catalogue API', h('label', {}, catCb, ' suggest paths from /v2/_catalog'), h('span', { class: 'dim', style: 'font-size:12px' }, ' (Docker Hub has none)')),
      grow('Custom paths', h('label', {}, customCb, ' users with image:custom may start any image under this registry')),
      testBox, err);
    const title = isNew ? 'Add registry' : (ro ? 'Registry ' : 'Edit registry ') + r.key;
    const save = async (close) => {
      err.textContent = '';
      const b = { key: keyIn.value.trim(), url: urlIn.value.trim(), auth, username: auth === 'anonymous' ? '' : userIn.value.trim(), password: replacing ? pwIn.value : '',
        clear_credential: clearCred && !pwIn.value, catalog: catCb.checked, allow_custom: customCb.checked };
      if (!r.ca_file) b.ca_pem = custCA.checked ? caPem.value : '';
      try {
        await A.api(isNew ? 'POST' : 'PUT', isNew ? '/admin/registries' : '/admin/registries/' + enc(r.key), b);
        close();
        await M.counts();
        adm().render();
      } catch (e) { err.textContent = A.errText(e); }
      return true;
    };
    const test = async () => {
      err.textContent = 'Testing…';
      try { r = await A.api('POST', '/admin/registries/' + enc(r.key) + '/test'); err.textContent = ''; draw(); } catch (e) { err.textContent = A.errText(e); }
      return true;
    };
    const del = async (close) => {
      if (!(await A.confirm('Remove registry ' + r.key + '?', [r.images ? r.images + ' image(s) use it: move or remove them first.' : 'No image uses it. Its stored credential is deleted.'], 'Remove', { danger: true }))) return true;
      try { await A.api('DELETE', '/admin/registries/' + enc(r.key)); close(); await M.counts(); adm().render(); } catch (e) { err.textContent = A.errText(e); }
      return true;
    };
    const buttons = [];
    if (!isNew && !ro) buttons.push({ label: 'Delete…', link: true, onClick: del });
    buttons.push({ label: ro ? 'Close' : 'Cancel' });
    if (!isNew) buttons.push({ label: 'Test connection', onClick: test });
    if (!ro) buttons.push({ label: 'Save', primary: true, onClick: save });
    A.modal({ title, wide: true, head: ro ? adm().lock() : r.managed_by === 'ui' && !isNew ? h('span', { class: 'dim', style: 'font-size:12px' }, 'UI-managed') : null, body: form,
      hint: 'Credentials are encrypted in PostgreSQL with the Core\'s key file, never returned by the API and never sent to the gateways. Test connection tests the saved settings.', buttons });
    draw();
    if (replace && !ro) setTimeout(() => pwIn.focus(), 50);
  };
})();
