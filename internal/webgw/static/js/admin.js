/* Admin UI (UX §5). Not mocked up: designed in the approved visual style. Values from the config file are locked
   ("Managed by config"); UI values hidden by the config file are shown greyed out as "shadowed" (Arch §9.1). */
'use strict';
(function () {
  const A = window.Airlock, h = A.h;
  const nav = A.$('#pnav'), body = A.$('#pbody');
  const sections = [['users', 'Users & roles', 'users'], ['login', 'Login & keys', 'key'], ['images', 'Image catalogue', 'box'], ['quotas', 'Quotas', 'hdd'],
    ['stats', 'Statistics', 'chart'], ['policy', 'Session policy', 'clock'], ['motd', 'MOTD', 'megaphone'], ['audit', 'Audit log', 'list']];
  let current = (location.hash || '#users').slice(1);
  let info = null, settings = {};
  const lock = () => h('span', { class: 'badge lock', title: 'Defined in the config file. Change it there; the Core reloads it automatically.' }, A.icon('lock'), ' Managed by config');
  const managed = (mb) => (mb === 'config' ? lock() : h('span', { class: 'dim', style: 'font-size:12px' }, 'UI'));
  const fail = (e) => A.alert('That didn\'t work', A.errText(e));
  const fmtVal = (v) => (v === null || v === undefined ? '—' : typeof v === 'string' ? v : JSON.stringify(v));

  async function loadSettings() {
    const list = await A.api('GET', '/admin/settings');
    settings = {};
    for (const s of list) settings[s.key] = s;
  }
  async function setSetting(key, value) {
    try { await A.api('PUT', '/admin/settings/' + encodeURIComponent(key), { value }); await loadSettings(); render(); } catch (e) { fail(e); }
  }
  async function clearSetting(key) {
    try { await A.api('DELETE', '/admin/settings/' + encodeURIComponent(key)); await loadSettings(); render(); } catch (e) { fail(e); }
  }

  // A setting row: value editor, Save, Reset to default, lock and shadowed value.
  function settingRow(key, label, help, kind, opts) {
    opts = opts || {};
    const s = settings[key] || { key, value: null, source: 'default', locked: false, kind };
    const def = (info && info.settings.find((d) => d.Key === key)) || {};
    let input;
    const v = s.value;
    if (kind === 'enum') input = h('select', {}, (s.enum || def.Enum || opts.enum || []).map((e) => h('option', { value: e, selected: v === e }, e)));
    else if (kind === 'text') input = h('textarea', { rows: 3, style: 'width:420px', value: v || '' });
    else input = h('input', { type: 'text', value: v === null || v === undefined ? '' : String(v), placeholder: opts.placeholder || '', style: 'width:' + (opts.width || 120) + 'px' });
    input.disabled = s.locked;
    const parse = () => {
      const raw = input.value.trim();
      if (kind === 'int' || kind === 'float') return raw === '' ? null : Number(raw);
      return input.value;
    };
    return h('div', { class: 'setting' + (s.locked ? ' locked' : '') },
      h('div', { class: 'sl' }, h('b', {}, label), h('span', {}, help || ''), h('span', { class: 'mono', style: 'display:block;font-size:11px' }, key)),
      h('div', { class: 'sv' }, input, opts.unit ? h('span', { class: 'dim' }, opts.unit) : null,
        s.locked ? lock() : h('span', { class: 'dim', style: 'font-size:12px' }, s.source === 'ui' ? 'set in the UI' : 'default' + (s.default !== undefined && s.default !== null ? ' (' + fmtVal(s.default) + ')' : '')),
        s.shadowed !== undefined && s.shadowed !== null ? h('span', { class: 'shadow', title: 'Your UI value is kept and comes back when the key is removed from the config file.' }, 'UI value (shadowed): ' + fmtVal(s.shadowed)) : null),
      h('div', { style: 'display:flex;gap:6px' }, h('button', { class: 'btn sm primary', disabled: s.locked, on: { click: () => setSetting(key, parse()) } }, 'Save'),
        h('button', { class: 'btn sm', disabled: s.locked || s.source !== 'ui', title: 'Remove the UI value', on: { click: () => clearSetting(key) } }, 'Reset')));
  }

  function renderNav() {
    A.clear(nav).append(h('div', { class: 'pt' }, 'Admin'));
    for (const [id, label, icon] of sections) nav.append(h('a', { href: '#' + id, class: id === current ? 'active' : '' }, A.icon(icon), label));
    nav.append(h('div', { class: 'pt', style: 'margin-top:16px' }, 'Go to'), h('a', { href: '/' }, A.icon('home'), 'Home'), h('a', { href: '/workspace' }, A.icon('terminal'), 'Workspace'));
  }

  async function render() {
    renderNav();
    A.clear(body);
    try {
      if (current === 'users') await users();
      else if (current === 'login') login();
      else if (current === 'images') await images();
      else if (current === 'quotas') await quotas();
      else if (current === 'stats') await stats();
      else if (current === 'policy') policy();
      else if (current === 'motd') motd();
      else if (current === 'audit') await audit();
    } catch (e) { body.append(h('p', { class: 'err' }, A.errText(e))); }
  }

  // ---------------------------------------------------------------- users & roles
  async function users() {
    const [list, roles] = await Promise.all([A.api('GET', '/admin/users'), A.api('GET', '/admin/roles')]);
    body.append(h('h2', {}, 'Users & roles'), h('p', { class: 'lead' }, 'Static users (v1). Admins can\'t see or revoke users\' SSH keys: to cut off access, disable the user (that blocks every login method). Users from the config file are locked.'));
    const t = h('table', { class: 't' }, h('tr', {}, ['User', 'Roles', 'Status', 'Sessions', 'Keys', 'Home', 'Last login', 'Managed', ''].map((x) => h('th', {}, x))));
    for (const u of list) {
      const ro = u.managed_by === 'config';
      t.append(h('tr', {}, h('td', {}, h('b', {}, u.username), u.display_name ? h('div', { class: 'dim', style: 'font-size:12px' }, u.display_name) : null),
        h('td', {}, u.roles.join(', ')), h('td', {}, u.disabled ? h('span', { class: 'badge err' }, 'disabled') : h('span', { class: 'badge' }, 'active')),
        h('td', {}, String(u.active_sessions)), h('td', {}, String(u.keys)),
        h('td', {}, A.gib(u.home_used) + ' / ' + A.quota(u.home_quota)), h('td', {}, u.last_login_at ? A.ago(u.last_login_at) + ' ago' : 'never'), h('td', {}, managed(u.managed_by)),
        h('td', { class: 'r' }, h('button', { class: 'btn sm', disabled: ro, on: { click: () => editUser(u, roles) } }, 'Edit'), ' ',
          h('button', { class: 'btn sm', disabled: ro, on: { click: () => patchUser(u.username, { disabled: !u.disabled }) } }, u.disabled ? 'Enable' : 'Disable'), ' ',
          h('button', { class: 'btn sm', disabled: ro, on: { click: () => resetPw(u) } }, 'Reset password'), ' ',
          h('button', { class: 'btn sm', disabled: ro, title: 'Delete the user, end their sessions and delete their home volume', on: { click: () => delUser(u) } }, A.icon('trash')))));
    }
    body.append(h('div', { class: 'panel' }, t));
    // create user
    const un = h('input', { type: 'text', placeholder: 'username' }), dn = h('input', { type: 'text', placeholder: 'Display name' }), pw = h('input', { type: 'password', placeholder: 'min 8 characters' });
    const rbox = h('span', {}, roles.map((r) => h('label', { style: 'margin-right:10px' }, h('input', { type: 'checkbox', value: r.name, checked: r.name === 'user' }), ' ' + r.name)));
    body.append(h('h3', {}, 'Create user'), h('div', { class: 'panel' }, h('div', { class: 'formrow' }, h('div', {}, h('label', { class: 'field' }, 'Username'), un), h('div', {}, h('label', { class: 'field' }, 'Display name'), dn),
      h('div', {}, h('label', { class: 'field' }, 'Password'), pw), h('div', {}, h('label', { class: 'field' }, 'Roles'), rbox),
      h('button', { class: 'btn primary', on: { click: async () => {
        const rs = [...rbox.querySelectorAll('input:checked')].map((x) => x.value);
        try { await A.api('POST', '/admin/users', { username: un.value.trim(), display_name: dn.value, password: pw.value, roles: rs }); render(); } catch (e) { fail(e); }
      } } }, 'Create'))));
    // roles
    const rt = h('table', { class: 't' }, h('tr', {}, ['Role', 'Permissions', 'Users', 'Managed', ''].map((x) => h('th', {}, x))));
    for (const r of roles) {
      const ro = r.managed_by === 'config';
      rt.append(h('tr', {}, h('td', {}, h('b', {}, r.name), h('div', { class: 'dim', style: 'font-size:12px' }, r.description)), h('td', {}, h('div', { class: 'chips' }, r.permissions.map((p) => h('span', {}, p)))),
        h('td', {}, String(r.users)), h('td', {}, managed(r.managed_by)),
        h('td', { class: 'r' }, h('button', { class: 'btn sm', disabled: ro, on: { click: () => editRole(r) } }, 'Edit'), ' ',
          h('button', { class: 'btn sm', disabled: ro || r.users > 0, title: r.users > 0 ? 'Still assigned to users' : '', on: { click: async () => { if (await A.confirm('Delete role ' + r.name + '?', [], 'Delete', { danger: true })) A.api('DELETE', '/admin/roles/' + r.name).then(render, fail); } } }, A.icon('trash')))));
    }
    body.append(h('h3', {}, 'Roles and permissions'), h('div', { class: 'panel' }, rt, h('div', { style: 'margin-top:10px' }, h('button', { class: 'btn', on: { click: () => editRole({ name: '', description: '', permissions: ['session:use'] }) } }, A.icon('plus'), ' New role'))));
  }
  const patchUser = (u, p) => A.api('PATCH', '/admin/users/' + u, p).then(render, fail);
  function editUser(u, roles) {
    const dn = h('input', { type: 'text', value: u.display_name, style: 'width:100%' });
    const boxes = roles.map((r) => h('label', { style: 'display:block' }, h('input', { type: 'checkbox', value: r.name, checked: u.roles.includes(r.name) }), ' ' + r.name, h('span', { class: 'dim' }, ' · ' + r.permissions.join(', '))));
    A.modal({ title: 'Edit ' + u.username, body: h('div', {}, h('label', { class: 'field' }, 'Display name'), dn, h('label', { class: 'field' }, 'Roles'), boxes),
      buttons: [{ label: 'Cancel', link: true }, { label: 'Save', primary: true, onClick: async (close) => {
        try { await A.api('PATCH', '/admin/users/' + u.username, { display_name: dn.value, roles: boxes.map((b) => b.querySelector('input')).filter((i) => i.checked).map((i) => i.value) }); close(); render(); } catch (e) { fail(e); }
        return true;
      } }] });
  }
  function resetPw(u) {
    const pw = h('input', { type: 'password', style: 'width:100%', autocomplete: 'new-password' });
    A.modal({ title: 'Reset password for ' + u.username, body: h('div', {}, h('label', { class: 'field' }, 'New password (min 8 characters)'), pw),
      buttons: [{ label: 'Cancel', link: true }, { label: 'Set password', primary: true, onClick: async (close) => { try { await A.api('PATCH', '/admin/users/' + u.username, { password: pw.value }); close(); render(); } catch (e) { fail(e); } return true; } }] });
  }
  async function delUser(u) {
    if (!(await A.confirm('Delete user ' + u.username + '?', ['Their sessions end, their home volume is deleted and their SSH keys are removed. This can\'t be undone.'], 'Delete user', { danger: true, warn: true }))) return;
    A.api('DELETE', '/admin/users/' + u.username).then(render, fail);
  }
  function editRole(r) {
    const name = h('input', { type: 'text', value: r.name, disabled: !!r.name, style: 'width:100%' });
    const desc = h('input', { type: 'text', value: r.description, style: 'width:100%' });
    const boxes = info.permissions.map((p) => h('label', { style: 'display:block' }, h('input', { type: 'checkbox', value: p, checked: r.permissions.includes(p) }), ' ', h('code', {}, p)));
    A.modal({ title: r.name ? 'Edit role ' + r.name : 'New role', body: h('div', {}, h('label', { class: 'field' }, 'Name'), name, h('label', { class: 'field' }, 'Description'), desc, h('label', { class: 'field' }, 'Permissions'), boxes),
      buttons: [{ label: 'Cancel', link: true }, { label: 'Save', primary: true, onClick: async (close) => {
        try { await A.api('PUT', '/admin/roles/' + encodeURIComponent(name.value.trim()), { description: desc.value, permissions: boxes.map((b) => b.querySelector('input')).filter((i) => i.checked).map((i) => i.value) }); close(); render(); } catch (e) { fail(e); }
        return true;
      } }] });
  }

  // ---------------------------------------------------------------- login & keys
  function login() {
    body.append(h('h2', {}, 'Login & keys'), h('p', { class: 'lead' }, 'Users manage their own SSH login keys (New and Delete) in the SSH menu and in All settings… › SSH keys. There is no switch to turn self-service keys off.'),
      h('div', { class: 'panel' }, settingRow('keys.max_per_user', 'Max SSH keys per user', 'Default 10. Existing keys above a lowered limit are kept.', 'int')),
      h('div', { class: 'panel' }, h('b', {}, 'Auth providers'), h('p', { class: 'dim', style: 'margin:4px 0 0' }, 'v1: static (users in the config file or created here). LDAP, OIDC and SAML come later.')));
  }

  // ---------------------------------------------------------------- image catalogue
  async function images() {
    const list = await A.api('GET', '/admin/images');
    const roles = await A.api('GET', '/admin/roles');
    body.append(h('h2', {}, 'Image catalogue'), h('p', { class: 'lead' }, 'Airlock never builds images; it pulls approved images from approved registries (' + ((info.registry_allow || []).join(', ') || 'any') + '). Deprecate a tag with an end-of-life date: it is flagged for users and blocked for new sessions after that date.'),
      h('div', { style: 'margin-bottom:12px' }, h('button', { class: 'btn', on: { click: () => A.api('POST', '/admin/images/check').then(() => A.toast('chk', { kind: 'info', title: 'Checking the registry', text: 'Tag digests refresh in the background (about a minute).' })) } }, A.icon('restart'), ' Check registry now')));
    for (const im of list) {
      const ro = im.managed_by === 'config';
      const tt = h('table', { class: 't' }, h('tr', {}, ['Tag', 'Version', 'Digest', 'Published', 'Status', 'End of life', 'In use', ''].map((x) => h('th', {}, x))));
      for (const t of im.tags) {
        const eol = h('input', { type: 'date', value: t.eol || '', disabled: ro });
        tt.append(h('tr', {}, h('td', { class: 'mono' }, t.tag), h('td', {}, t.version || '-'), h('td', { class: 'mono', title: t.digest }, t.digest ? A.short(t.digest) : '-'),
          h('td', {}, t.published_at ? A.ago(t.published_at) + ' ago' : '-'),
          h('td', {}, !t.approved ? h('span', { class: 'badge err' }, 'not approved') : t.deprecated ? h('span', { class: 'badge warn' }, 'deprecated') : h('span', { class: 'badge' }, 'approved')),
          h('td', {}, eol), h('td', {}, String(t.in_use)),
          h('td', { class: 'r' }, h('button', { class: 'btn sm', disabled: ro, on: { click: () => saveTag(im.name, Object.assign({}, t, { approved: !t.approved, eol: eol.value })) } }, t.approved ? 'Unapprove' : 'Approve'), ' ',
            h('button', { class: 'btn sm', disabled: ro, on: { click: () => saveTag(im.name, Object.assign({}, t, { deprecated: !t.deprecated, eol: eol.value })) } }, t.deprecated ? 'Undeprecate' : 'Deprecate'), ' ',
            h('button', { class: 'btn sm', disabled: ro, title: 'Save the end-of-life date', on: { click: () => saveTag(im.name, Object.assign({}, t, { eol: eol.value })) } }, 'Save EOL'), ' ',
            h('button', { class: 'btn sm', disabled: ro, on: { click: () => A.api('DELETE', '/admin/images/' + im.name + '/tags/' + encodeURIComponent(t.tag)).then(render, fail) } }, A.icon('trash')))));
      }
      const newTag = h('input', { type: 'text', placeholder: 'tag, e.g. 1.2', disabled: ro, style: 'width:120px' });
      body.append(h('div', { class: 'panel' },
        h('div', { style: 'display:flex;align-items:center;gap:10px;flex-wrap:wrap' }, h('b', { class: 'mono', style: 'font-size:16px' }, im.name), h('span', { class: 'dim mono' }, im.repository),
          im.approved ? null : h('span', { class: 'badge err' }, 'not approved'), im.roles.length ? h('span', { class: 'badge' }, 'only for: ' + im.roles.join(', ')) : null, managed(im.managed_by),
          h('span', { style: 'flex:1' }), h('button', { class: 'btn sm', disabled: ro, on: { click: () => editImage(im, roles, false) } }, 'Edit'),
          h('button', { class: 'btn sm', disabled: ro, on: { click: async () => { if (await A.confirm('Remove ' + im.name + ' from the catalogue?', ['Running sessions are not affected.'], 'Remove', { danger: true })) A.api('DELETE', '/admin/images/' + im.name).then(render, fail); } } }, A.icon('trash'))),
        h('p', { style: 'margin:6px 0' }, im.description), im.tools.length ? h('div', { class: 'chips' }, im.tools.map((x) => h('span', {}, x))) : null, tt,
        ro ? null : h('div', { class: 'formrow', style: 'margin-top:8px' }, newTag, h('button', { class: 'btn sm', on: { click: () => saveTag(im.name, { tag: newTag.value.trim(), approved: true, deprecated: false, eol: '' }) } }, A.icon('plus'), ' Add tag'))));
    }
    body.append(h('button', { class: 'btn primary', on: { click: () => editImage({ name: '', repository: (info.registry_allow || [''])[0] + 'airlock/', description: '', tools: [], roles: [], approved: true }, roles, true) } }, A.icon('plus'), ' Add image'));
  }
  const saveTag = (img, t) => A.api('PUT', '/admin/images/' + img + '/tags/' + encodeURIComponent(t.tag), t).then(render, fail);
  function editImage(im, roles, create) {
    const name = h('input', { type: 'text', value: im.name, disabled: !create, style: 'width:100%' });
    const repo = h('input', { type: 'text', value: im.repository, style: 'width:100%' });
    const desc = h('input', { type: 'text', value: im.description, style: 'width:100%' });
    const tools = h('input', { type: 'text', value: im.tools.join(', '), style: 'width:100%' });
    const appr = h('input', { type: 'checkbox', checked: im.approved });
    const rboxes = roles.map((r) => h('label', { style: 'margin-right:10px' }, h('input', { type: 'checkbox', value: r.name, checked: im.roles.includes(r.name) }), ' ' + r.name));
    A.modal({ title: create ? 'Add image' : 'Edit ' + im.name, body: h('div', {}, h('label', { class: 'field' }, 'Name (as users see it)'), name, h('label', { class: 'field' }, 'Repository (without tag)'), repo,
      h('label', { class: 'field' }, 'Description'), desc, h('label', { class: 'field' }, 'Tools (comma separated)'), tools,
      h('label', { class: 'field' }, 'Restrict to roles (none = everyone)'), h('div', {}, rboxes), h('label', { class: 'field' }, 'Approval'), h('label', {}, appr, ' approved'),
      create ? h('p', { class: 'dim', style: 'font-size:12px' }, 'The tag latest is added automatically; add more tags afterwards.') : null),
    buttons: [{ label: 'Cancel', link: true }, { label: 'Save', primary: true, onClick: async (close) => {
      const body2 = { name: name.value.trim(), repository: repo.value.trim(), description: desc.value, tools: tools.value.split(',').map((x) => x.trim()).filter(Boolean),
        roles: rboxes.map((b) => b.querySelector('input')).filter((i) => i.checked).map((i) => i.value), approved: appr.checked };
      try { await A.api(create ? 'POST' : 'PUT', create ? '/admin/images' : '/admin/images/' + im.name, body2); close(); render(); } catch (e) { fail(e); }
      return true;
    } }] });
  }

  // ---------------------------------------------------------------- quotas
  const qlabels = { home_gib: ['Home size', 'GiB'], cpus: ['CPU per session', 'CPUs'], memory_gib: ['Memory per session', 'GiB'], max_sessions: ['Max sessions', ''] };
  async function quotas() {
    const [users, roles] = await Promise.all([A.api('GET', '/admin/users'), A.api('GET', '/admin/roles')]);
    body.append(h('h2', {}, 'Quotas'), h('p', { class: 'lead' }, 'Defaults apply to everyone. A per-user override wins over role overrides; with several roles the most generous role override applies. Home sizes are soft quotas in this PoC (docker storage driver): usage is measured and new sessions are blocked when home is full. Changing a home size is how you resize a home.'));
    const def = h('div', { class: 'panel' }, h('b', {}, 'Defaults'));
    for (const f of info.quota_fields) def.append(settingRow('quota.default.' + f, qlabels[f][0], '', f === 'max_sessions' ? 'int' : 'float', { unit: qlabels[f][1] }));
    body.append(def);
    const grid = (kind, names) => {
      const t = h('table', { class: 't' }, h('tr', {}, h('th', {}, kind === 'role' ? 'Role' : 'User'), info.quota_fields.map((f) => h('th', {}, qlabels[f][0] + (qlabels[f][1] ? ' (' + qlabels[f][1] + ')' : '')))));
      for (const n of names) {
        const row = h('tr', {}, h('td', {}, h('b', {}, n)));
        for (const f of info.quota_fields) {
          const key = 'quota.' + kind + '.' + n + '.' + f;
          const s = settings[key];
          const v = s && s.value !== null ? s.value : '';
          const inp = h('input', { type: 'text', value: String(v), placeholder: 'inherit', style: 'width:70px', disabled: !!(s && s.locked) });
          const cell = h('td', {}, inp, ' ', s && s.locked ? lock() : h('button', { class: 'btn sm', title: 'Save override (empty = inherit)', on: { click: () => (inp.value.trim() === '' ? clearSetting(key) : setSetting(key, Number(inp.value))) } }, A.icon('check')),
            s && s.shadowed !== undefined && s.shadowed !== null ? h('div', { class: 'shadow' }, 'UI value (shadowed): ' + fmtVal(s.shadowed)) : null);
          row.append(cell);
        }
        t.append(row);
      }
      return t;
    };
    body.append(h('h3', {}, 'Per role'), h('div', { class: 'panel' }, grid('role', roles.map((r) => r.name))));
    body.append(h('h3', {}, 'Per user'), h('div', { class: 'panel' }, grid('user', users.map((u) => u.username))));
  }

  // ---------------------------------------------------------------- statistics
  async function stats() {
    const st = await A.api('GET', '/admin/stats');
    body.append(h('h2', {}, 'Statistics'), h('p', { class: 'lead' }, 'Live numbers from the state store and the audit log.'),
      h('div', {}, [[st.sessions.running, 'running sessions'], [st.sessions.attached, 'attached now'], [st.sessions.starting, 'starting'], [st.sessions.ended, 'ended (kept)'], [st.users, 'users']]
        .map(([n, l]) => h('div', { class: 'stat' }, h('b', {}, String(n)), h('span', {}, l)))));
    const at = h('table', { class: 't' }, h('tr', {}, ['User', 'Session', 'Image', 'State', 'Terminal', 'Up', ''].map((x) => h('th', {}, x))));
    for (const s of st.active) at.append(h('tr', {}, h('td', {}, s.user), h('td', {}, '#' + s.number + (s.name ? ' ' + s.name : '')), h('td', { class: 'mono' }, s.ref), h('td', {}, s.state),
      h('td', {}, s.attached ? 'attached (' + s.channel + ')' : 'detached'), h('td', {}, s.started_at ? A.ago(s.started_at) : '-'),
      h('td', { class: 'r' }, h('button', { class: 'btn sm', on: { click: async () => { if (await A.confirm('Stop ' + s.user + ' #' + s.number + '?', ['The user sees "stopped by an admin". Their home is kept.'], 'Stop', { danger: true })) A.api('POST', '/admin/sessions/' + s.user + '/' + s.number + '/stop').then(render, fail); } } }, 'Stop'))));
    if (!st.active.length) at.append(h('tr', {}, h('td', { class: 'dim', colspan: 7 }, 'No active sessions.')));
    body.append(h('h3', {}, 'Active sessions'), h('div', { class: 'panel' }, at));
    const maxStarts = Math.max(1, ...st.per_image.map((r) => r.starts));
    body.append(h('h3', {}, 'Usage per image (last 30 days)'), h('div', { class: 'panel' }, st.per_image.length ? h('table', { class: 't' }, h('tr', {}, ['Image', 'Starts', '', 'Active now'].map((x) => h('th', {}, x))),
      st.per_image.map((r) => h('tr', {}, h('td', { class: 'mono' }, r.image), h('td', {}, String(r.starts)), h('td', { style: 'width:40%' }, h('div', { class: 'hbar' }, h('i', { style: 'width:' + (r.starts / maxStarts) * 100 + '%' }))), h('td', {}, String(r.active)))))
      : h('span', { class: 'dim' }, 'No sessions started yet.')));
    const users = await A.api('GET', '/admin/users');
    const quotaOf = Object.fromEntries(users.map((u) => [u.username, u.home_quota]));
    body.append(h('h3', {}, 'Storage usage (pool ' + info.pool + ', ' + (info.hard_quota ? 'hard' : 'soft') + ' quotas)'), h('div', { class: 'panel' }, st.storage.length ? h('table', { class: 't' }, h('tr', {}, ['User', 'Volume', 'Used', '', 'Measured'].map((x) => h('th', {}, x))),
      st.storage.map((r) => { const q = quotaOf[r.user] || 1; const p = Math.min(100, (r.used_bytes / q) * 100); return h('tr', {}, h('td', {}, r.user), h('td', { class: 'mono' }, r.volume), h('td', {}, A.gib(r.used_bytes) + ' / ' + A.quota(q)),
        h('td', { style: 'width:30%' }, h('div', { class: 'hbar' + (p >= 90 ? ' full' : '') }, h('i', { style: 'width:' + p + '%' }))), h('td', {}, r.measured_at ? A.ago(r.measured_at) + ' ago' : '-')); }))
      : h('span', { class: 'dim' }, 'No home volumes yet.')));
    const maxL = Math.max(1, ...st.logins.map((r) => r.success + r.failure));
    body.append(h('h3', {}, 'Logins over time (14 days)'), h('div', { class: 'panel' }, st.logins.length ? h('div', { class: 'chart' }, st.logins.map((r) => h('div', { class: 'c', title: r.day + ': ' + r.success + ' ok, ' + r.failure + ' failed, ' + r.users + ' users' },
      h('span', {}, String(r.success)), h('i', { class: 'f', style: 'height:' + (r.failure / maxL) * 100 + 'px' }), h('i', { style: 'height:' + (r.success / maxL) * 100 + 'px' }), h('span', {}, r.day.slice(5)))))
      : h('span', { class: 'dim' }, 'No logins yet.'), h('div', { class: 'dim', style: 'font-size:12px;margin-top:6px' }, 'Blue: successful logins · red: failures (SSH and web)')));
  }

  // ---------------------------------------------------------------- policy, motd, audit
  function policy() {
    body.append(h('h2', {}, 'Session policy'), h('p', { class: 'lead' }, 'What happens to sessions with no terminal attached (UX §1.1). "End" always means: stop and remove the container, keep the record so the user can recreate it.'),
      h('div', { class: 'panel' }, settingRow('session.idle_policy', 'Idle policy', 'stop-on-disconnect · idle-timeout · keep-running', 'enum'),
        settingRow('session.idle_timeout', 'Idle timeout', 'No terminal attached for this long (idle-timeout policy), e.g. 8h, 30m', 'duration', { placeholder: '8h' }),
        settingRow('session.retention', 'Ended session retention', 'Ended sessions are removed from users\' lists after this, e.g. 7d', 'duration', { placeholder: '7d' })));
  }
  function motd() {
    body.append(h('h2', {}, 'Message of the day'), h('p', { class: 'lead' }, 'Shown on the SSH intro screen and as a toast on the web (users see it again only when the text changes). Empty = no message.'),
      h('div', { class: 'panel' }, settingRow('motd', 'Message', '', 'text')));
  }
  async function audit() {
    const list = await A.api('GET', '/admin/audit?limit=200');
    body.append(h('h2', {}, 'Audit log'), h('p', { class: 'lead' }, 'The latest 200 events. The full stream is written as JSON lines to stdout and to /var/log/airlock/audit.jsonl in the core container (stand-in for the SIEM forwarder).'));
    const t = h('table', { class: 't auditrow' }, h('tr', {}, ['Time', 'Type', 'User', 'Channel', 'IP', 'Details'].map((x) => h('th', {}, x))));
    for (const e of list) t.append(h('tr', {}, h('td', {}, A.date(e.ts)), h('td', {}, e.type), h('td', {}, e.user), h('td', {}, e.channel), h('td', {}, e.ip), h('td', { style: 'max-width:520px;overflow-wrap:anywhere' }, JSON.stringify(e.data))));
    body.append(h('div', { class: 'panel', style: 'max-width:none' }, t));
  }

  window.addEventListener('hashchange', () => { current = (location.hash || '#users').slice(1); render(); });
  let booted = false;
  A.onMe(async () => {
    if (booted) return;
    booted = true;
    if (!A.isAdmin()) { A.clear(body).append(h('h2', {}, 'Admin'), h('p', {}, 'You don\'t have admin permissions.')); return; }
    try { info = await A.api('GET', '/admin/info'); await loadSettings(); } catch (e) { body.append(h('p', { class: 'err' }, A.errText(e))); return; }
    render();
  });
  A.noToasts = true;
  A.boot({ crumb: 'Admin', poll: 30000 }).catch(() => {});
})();
