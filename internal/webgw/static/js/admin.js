/* Admin UI (UX §5). Not mocked up: designed in the approved visual style. Values from the config file are locked
   ("Managed by config"); UI values hidden by the config file are shown greyed out as "shadowed" (Arch §9.1). */
'use strict';
(function () {
  const A = window.Airlock, h = A.h;
  const nav = A.$('#pnav'), body = A.$('#pbody');
  const sections = [['users', 'Users & roles', 'users'], ['requests', 'Access requests', 'inbox'], ['login', 'Login & keys', 'key'], ['images', 'Image catalogue', 'box'], ['quotas', 'Quotas', 'hdd'],
    ['stats', 'Statistics', 'chart'], ['policy', 'Session policy', 'clock'], ['motd', 'MOTD', 'megaphone'], ['audit', 'Audit log', 'list']];
  const section = () => { const x = (location.hash || '#users').slice(1); return x.startsWith('users') ? 'users' : x; };
  let current = section();
  let info = null, settings = {}, pending = 0, reqTab = 'pending';
  const ext = () => ((info && info.providers) || []).find((p) => p.name !== 'static');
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
    for (const [id, label, icon] of sections) {
      nav.append(h('a', { href: '#' + id, class: id === current ? 'active' : '' }, A.icon(icon), label,
        id === 'requests' && pending > 0 ? h('span', { class: 'nbadge', title: pending + ' pending' }, String(pending)) : null));
    }
    nav.append(h('div', { class: 'pt', style: 'margin-top:16px' }, 'Go to'), h('a', { href: '/' }, A.icon('home'), 'Home'), h('a', { href: '/workspace' }, A.icon('terminal'), 'Workspace'));
  }

  async function loadCounts() {
    try { pending = (await A.api('GET', '/admin/access-requests/counts')).pending || 0; } catch (e) { pending = 0; }
  }

  async function render() {
    await loadCounts();
    renderNav();
    A.clear(body);
    try {
      if (current === 'users') await users();
      else if (current === 'requests') await requests();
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
  // Status: active, disabled (and by whom, when an IdP or the directory did it), or deprovisioned by SCIM.
  const userStatus = (u) => {
    if (u.deprovisioned_at) return h('span', { class: 'badge err', title: 'Deleted in the identity provider (SCIM) on ' + A.time(u.deprovisioned_at) + '. Delete the account to remove its home.' }, 'deprovisioned');
    if (!u.disabled) return h('span', { class: 'badge' }, 'active');
    const by = { scim: 'by SCIM', directory: 'by directory sync' }[u.disabled_by];
    return h('span', {}, h('span', { class: 'badge err' }, 'disabled'), by ? h('div', { class: 'dim', style: 'font-size:11px' }, by) : null);
  };
  const scimTag = () => h('span', { class: 'badge', title: 'Name, e-mail and active state come from the identity provider (SCIM).' }, 'SCIM');
  const provTag = (u) => h('span', { class: 'ptag' + (u.provider === 'static' ? '' : ' ext') }, u.provider_name || u.provider);
  const requestsBanner = () => (pending > 0 ? h('div', { class: 'abanner' }, A.icon('inbox'),
    h('span', {}, h('b', {}, pending + ' access request' + (pending === 1 ? '' : 's')), ' waiting'),
    h('button', { class: 'btn sm', on: { click: () => { location.hash = '#requests'; } } }, 'Review')) : null);

  async function users() {
    const [list, roles] = await Promise.all([A.api('GET', '/admin/users'), A.api('GET', '/admin/roles')]);
    body.append(requestsBanner(), h('h2', {}, 'Users & roles'));
    const t = h('table', { class: 't' }, h('tr', {}, ['User', 'Provider', 'Roles', 'Status', 'Sessions', 'Keys', 'Home', 'Last login', 'Managed', ''].map((x) => h('th', {}, x))));
    for (const u of list) {
      const ro = u.managed_by === 'config';
      const external = u.provider !== 'static';
      const pwTitle = external ? 'Password is managed in ' + u.provider_name : ro ? 'Managed by config' : '';
      t.append(h('tr', {}, h('td', {}, h('b', {}, u.username), u.display_name ? h('div', { class: 'dim', style: 'font-size:12px' }, u.display_name) : null),
        h('td', {}, provTag(u)),
        h('td', {}, u.roles.join(', '), u.roles_from_scim ? h('div', { class: 'dim', style: 'font-size:11px' }, 'set by SCIM groups') : null), h('td', {}, userStatus(u)),
        h('td', {}, String(u.active_sessions)), h('td', {}, String(u.keys)),
        h('td', {}, A.gib(u.home_used) + ' / ' + A.quota(u.home_quota)), h('td', {}, u.last_login_at ? A.since(u.last_login_at) : 'never'), h('td', {}, u.managed_by === 'scim' ? scimTag() : managed(u.managed_by)),
        h('td', { class: 'r', style: 'white-space:nowrap' }, h('button', { class: 'btn sm', disabled: ro, on: { click: () => editUser(u, roles) } }, 'Edit'), ' ',
          h('button', { class: 'btn sm', disabled: ro, on: { click: () => patchUser(u.username, { disabled: !u.disabled }) } }, u.disabled ? 'Enable' : 'Disable'), ' ',
          h('button', { class: 'btn sm', disabled: ro || external, title: pwTitle || null, on: { click: () => resetPw(u) } }, 'Reset password'), ' ',
          h('button', { class: 'btn sm', disabled: ro, title: 'Delete the user, end their sessions and delete their home volume', on: { click: () => delUser(u) } }, A.icon('trash')))));
    }
    body.append(h('div', { class: 'panel', style: 'max-width:none' }, t), addUserForm(roles));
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
    if (location.hash === '#users-add') { const f = A.$('#addUser'); if (f) { f.scrollIntoView(); f.querySelector('input').focus(); } }
  }

  // Add user: a local account (with password) or an external user in advance (no password, UX §5).
  function addUserForm(roles) {
    const e = ext();
    const sel = e ? h('select', {}, h('option', { value: e.name }, e.display_name), h('option', { value: 'static' }, 'Local account')) : null;
    const un = h('input', { type: 'text', placeholder: 'username', autocomplete: 'off' });
    const dn = h('input', { type: 'text' });
    const pw = h('input', { type: 'password', placeholder: 'min 8 characters', autocomplete: 'new-password' });
    const pwBox = h('div', {}, h('label', { class: 'field' }, 'Password'), pw);
    const hint = h('div', { class: 'dim', style: 'font-size:12px;margin-top:8px' });
    const rbox = h('span', {}, roles.map((r) => h('label', { style: 'margin-right:10px' }, h('input', { type: 'checkbox', value: r.name, checked: r.name === 'user' }), ' ' + r.name)));
    const sync = () => {
      const external = sel && sel.value !== 'static';
      pwBox.style.display = external ? 'none' : '';
      dn.placeholder = external ? 'from ' + e.display_name : 'Display name';
      hint.textContent = external ? 'Must match the ' + e.display_name + ' username.' : '';
    };
    if (sel) sel.addEventListener('change', sync);
    sync();
    const create = async () => {
      const provider = sel ? sel.value : 'static';
      const rs = [...rbox.querySelectorAll('input:checked')].map((x) => x.value);
      const req = { username: un.value.trim(), display_name: dn.value, roles: rs, provider };
      if (provider === 'static') req.password = pw.value;
      try { await A.api('POST', '/admin/users', req); location.hash = '#users'; render(); } catch (x) { fail(x); }
    };
    return [h('h3', {}, 'Add user'), h('div', { class: 'panel', id: 'addUser' }, h('div', { class: 'formrow' },
      sel ? h('div', {}, h('label', { class: 'field' }, 'Signs in with'), sel) : null,
      h('div', {}, h('label', { class: 'field' }, 'Username'), un), h('div', {}, h('label', { class: 'field' }, 'Display name (optional)'), dn),
      pwBox, h('div', {}, h('label', { class: 'field' }, 'Roles'), rbox),
      h('button', { class: 'btn primary', on: { click: create } }, 'Create')), hint)];
  }

  // ---------------------------------------------------------------- access requests (B4, Q37)
  // "2 days ago" / "in 28 days" (long form, as in the approved mockup).
  function rel(t) {
    const s = (new Date(t).getTime() - Date.now()) / 1000, a = Math.abs(s);
    const [n, u] = a < 90 ? [0, ''] : a < 5400 ? [Math.round(a / 60), 'minute'] : a < 129600 ? [Math.round(a / 3600), 'hour'] : [Math.round(a / 86400), 'day'];
    if (!u) return 'just now';
    const txt = n + ' ' + u + (n === 1 ? '' : 's');
    return s < 0 ? txt + ' ago' : 'in ' + txt;
  }
  const person = (r) => h('td', { class: 'person' }, h('b', {}, r.display_name || r.username), h('span', { class: 'mono' }, r.username), r.email ? h('span', { class: 'em' }, r.email) : null);
  const firstName = (r) => (r.display_name || r.username).split(/\s+/)[0];

  async function requests() {
    const l = await A.api('GET', '/admin/access-requests?status=' + reqTab);
    pending = l.counts.pending || 0;
    renderNav();
    body.append(h('h2', {}, 'Access requests'), h('div', { class: 'atabs' }, [['pending', 'Pending'], ['rejected', 'Rejected'], ['expired', 'Expired'], ['approved', 'Approved']].map(([k, label]) =>
      h('a', { href: '#requests', class: reqTab === k ? 'active' : '', on: { click: (e) => { e.preventDefault(); reqTab = k; render(); } } }, label + ' (' + (l.counts[k] || 0) + ')'))));
    if (!l.requests.length) {
      if (reqTab === 'pending') {
        body.append(h('div', { class: 'panel aempty', style: 'max-width:none' }, A.icon('checkc'), h('b', {}, 'No pending requests'),
          h('button', { class: 'btn', on: { click: () => { location.hash = '#users-add'; current = 'users'; render(); } } }, A.icon('plus'), ' Add user')));
      } else body.append(h('div', { class: 'panel dim' }, 'Nothing here.'));
      return;
    }
    const pendingTab = reqTab === 'pending';
    const cols = pendingTab ? ['Person', 'Reason', 'Requested', 'Expires', ''] : ['Person', 'Reason', 'Requested', reqTab === 'expired' ? 'Expired' : 'Decided', 'By', reqTab === 'approved' ? 'Roles' : 'Note'];
    const t = h('table', { class: 't' }, h('tr', {}, cols.map((x) => h('th', {}, x))));
    for (const r of l.requests) {
      const reason = r.reason ? h('td', { style: 'max-width:380px;white-space:pre-wrap' }, r.reason) : h('td', { class: 'dim' }, 'no reason given');
      if (pendingTab) {
        const soon = (new Date(r.expires_at).getTime() - Date.now()) / 86400000 <= 7;
        t.append(h('tr', {}, person(r), reason, h('td', {}, rel(r.created_at)), h('td', { class: soon ? 'warn' : '' }, rel(r.expires_at)),
          h('td', { class: 'r', style: 'white-space:nowrap' }, h('button', { class: 'btn sm', on: { click: () => rejectReq(r) } }, 'Reject…'), ' ',
            h('button', { class: 'btn sm primary', on: { click: () => approveReq(r) } }, 'Approve…'))));
      } else {
        t.append(h('tr', {}, person(r), reason, h('td', {}, rel(r.created_at)), h('td', {}, r.decided_at ? rel(r.decided_at) : '—'),
          h('td', {}, r.decided_by || (reqTab === 'expired' ? 'system' : '—')),
          h('td', { style: 'max-width:300px;white-space:pre-wrap' }, reqTab === 'approved' ? (r.roles || []).join(', ') : r.note || '—')));
      }
    }
    body.append(h('div', { class: 'panel', style: 'max-width:none' }, t));
  }

  async function approveReq(r) {
    const roles = await A.api('GET', '/admin/roles');
    const boxes = roles.map((x) => h('label', { style: 'margin-right:14px' }, h('input', { type: 'checkbox', value: x.name, checked: x.name === 'user' }), ' ' + x.name));
    A.modal({ title: 'Approve ' + (r.display_name || r.username), body: h('div', {},
      h('div', { class: 'idbox' }, h('span', { class: 'k' }, 'Username'), h('span', { class: 'mono' }, r.username), h('span', { class: 'k' }, 'Email'), h('span', {}, r.email || '—'),
        h('span', { class: 'k' }, 'Provider'), h('span', {}, r.provider_name)),
      h('label', { class: 'field' }, 'Roles'), h('div', {}, boxes)),
    buttons: [{ label: 'Cancel', link: true }, { label: 'Approve', primary: true, onClick: async (close) => {
      const rs = boxes.map((b) => b.querySelector('input')).filter((i) => i.checked).map((i) => i.value);
      try { await A.api('POST', '/admin/access-requests/' + r.id + '/approve', { roles: rs }); close(); render(); } catch (e) { fail(e); }
      return true;
    } }] });
  }

  function rejectReq(r) {
    const note = h('textarea', { rows: 3, maxlength: 500, style: 'width:100%' });
    A.modal({ title: 'Reject ' + (r.display_name || r.username) + '\'s request?', body: h('div', {}, h('label', { class: 'field' }, 'Note to ' + firstName(r) + ' (optional)'), note),
      buttons: [{ label: 'Cancel', link: true }, { label: 'Reject', danger: true, onClick: async (close) => {
        try { await A.api('POST', '/admin/access-requests/' + r.id + '/reject', { note: note.value }); close(); render(); } catch (e) { fail(e); }
        return true;
      } }] });
  }
  const patchUser = (u, p) => A.api('PATCH', '/admin/users/' + u, p).then(render, fail);
  function editUser(u, roles) {
    const scimName = u.managed_by === 'scim', scimRoles = !!u.roles_from_scim;
    const dn = h('input', { type: 'text', value: u.display_name, style: 'width:100%', disabled: scimName });
    const boxes = roles.map((r) => h('label', { style: 'display:block' }, h('input', { type: 'checkbox', value: r.name, checked: u.roles.includes(r.name), disabled: scimRoles }), ' ' + r.name, h('span', { class: 'dim' }, ' · ' + r.permissions.join(', '))));
    const hint = (t) => h('div', { class: 'dim', style: 'font-size:12px;margin-top:4px' }, A.icon('lock'), ' ' + t);
    A.modal({ title: 'Edit ' + u.username, body: h('div', {}, h('label', { class: 'field' }, 'Display name'), dn, scimName ? hint('Managed by SCIM: change it in the identity provider.') : null,
      h('label', { class: 'field' }, 'Roles'), boxes, scimRoles ? hint('Set by SCIM groups: change the group membership in the identity provider.') : null),
      buttons: [{ label: 'Cancel', link: true }, { label: 'Save', primary: true, onClick: async (close) => {
        const p = {};
        if (!scimName) p.display_name = dn.value;
        if (!scimRoles) p.roles = boxes.map((b) => b.querySelector('input')).filter((i) => i.checked).map((i) => i.value);
        try { await A.api('PATCH', '/admin/users/' + u.username, p); close(); render(); } catch (e) { fail(e); }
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
  // Read-only sign-in providers (UX §5): providers are config-file only; secrets are shown as file paths, never values.
  function login() {
    const provs = (info && info.providers) || [];
    const e = ext();
    const pt = h('table', { class: 't' }, h('tr', {}, ['Provider', 'Used for', 'Users', ''].map((x) => h('th', {}, x))));
    for (const p of provs) {
      pt.append(h('tr', {}, h('td', {}, h('b', {}, p.display_name)), h('td', {}, p.used_for), h('td', {}, String(p.users)), h('td', { class: 'r' }, lock())));
    }
    body.append(h('h2', {}, 'Login & keys'), h('p', { class: 'lead' }, 'Set in the config file.'),
      h('h3', {}, 'Sign-in providers'), h('div', { class: 'panel' }, pt));
    if (e && e.ldap) {
      const l = e.ldap, c = (t) => h('code', {}, t), sep = () => h('span', { class: 'dim' }, ' · ');
      const tlsMode = l.urls.some((u) => u.startsWith('ldaps://')) ? 'LDAPS' : l.start_tls ? 'StartTLS' : 'none (insecure, dev only)';
      const status = h('span', { class: 'dim' }, 'checking…');
      const kv = [
        ['Type', [c('ldap'), l.active_directory !== false ? ' (Active Directory)' : '']],
        ['Server', l.urls.map((u, i) => [i ? ', ' : '', c(u)])],
        ['TLS', [tlsMode, l.ca_file ? [sep(), 'CA bundle ', c(l.ca_file)] : null]],
        ['Service account', [c(l.bind_dn), sep(), 'password file ', c(l.bind_password_file)]],
        ['User search', ['base ', c(l.base_dn), sep(), 'filter ', c(l.user_filter), l.upn_login ? [sep(), 'UPN ', c(l.upn_filter)] : null]],
        ['Attributes', ['username ', c(l.attributes.username), sep(), 'name ', c(l.attributes.display_name), sep(), 'email ', c(l.attributes.email)]],
        ['SSH', e.ssh],
        ['Status', status],
      ];
      body.append(h('h3', {}, e.display_name + ' settings'), h('div', { class: 'panel' }, h('div', { class: 'kv2' }, kv.map(([k, v]) => [h('span', { class: 'dim' }, k), h('span', {}, v)]))));
      A.api('GET', '/admin/providers/check').then((r) => {
        A.clear(status);
        if (!r) return;
        const at = A.time(r.checked_at);
        if (r.ok) status.replaceWith(h('span', {}, h('span', { class: 'ok' }, '● reachable'), ' · bind + search ' + r.ms + ' ms · checked ' + at));
        else status.replaceWith(h('span', {}, h('span', { class: 'err' }, '● ' + r.error), ' · checked ' + at));
      }, (x) => status.replaceWith(h('span', { class: 'err' }, A.errText(x))));
    }
    if (e && e.oidc) {
      const o = e.oidc, c = (t) => h('code', {}, t), sep = () => h('span', { class: 'dim' }, ' · ');
      const status = h('span', { class: 'dim' }, 'checking…');
      const kv = [
        ['Type', c('oidc')],
        ['Issuer', [c(o.issuer), o.discovery_url && o.discovery_url !== o.issuer + '/.well-known/openid-configuration' ? [sep(), 'discovery ', c(o.discovery_url)] : null]],
        ['Client', ['ID ', c(o.client_id), sep(), 'secret file ', c(o.client_secret_file)]],
        ['Username claim', c(o.username_claim)],
        ['Scopes', c((o.scopes || []).join(' '))],
        ['Redirect URI', c(o.redirect_url)],
        ['SSH', e.ssh],
        ['Status', status],
      ];
      body.append(h('h3', {}, e.display_name + ' settings'), h('div', { class: 'panel' }, h('div', { class: 'kv2' }, kv.map(([k, v]) => [h('span', { class: 'dim' }, k), h('span', {}, v)]))));
      A.api('GET', '/admin/providers/check').then((r) => {
        if (!r) return;
        const at = A.time(r.checked_at);
        if (r.ok) status.replaceWith(h('span', {}, h('span', { class: 'ok' }, '● discovery OK'), ' · ' + r.ms + ' ms · checked ' + at));
        else status.replaceWith(h('span', {}, h('span', { class: 'err' }, '● ' + r.error), ' · checked ' + at));
      }, (x) => status.replaceWith(h('span', { class: 'err' }, A.errText(x))));
    }
    if (e) {
      const holder = h('div', {});
      body.append(h('h3', { id: 'provisioning' }, 'Provisioning'), holder);
      provisioning(holder).catch((x) => holder.append(h('p', { class: 'err' }, A.errText(x))));
    }
    body.append(h('h3', {}, 'SSH keys'), h('div', { class: 'panel' }, settingRow('keys.max_per_user', 'Max SSH keys per user', 'Default 10. Existing keys above a lowered limit are kept.', 'int')));
  }

  // ---------------------------------------------------------------- provisioning (B7/B8)
  // Who gets an account without an admin: auto-provisioning (off / all / ordered rules with roles), the access
  // request switch, SCIM (status + group → roles) and the LDAP directory sync. Not mocked up (D3): existing style.
  const RULE_TYPES = {
    ldap_group: ['Group (nested)', 'CN=Airlock Users,OU=Groups,DC=corp,DC=example', 'ldap'],
    ldap_filter: ['LDAP filter', '(employeeType=FTE)', 'ldap'],
    ldap_ou: ['OU / subtree', 'OU=Staff,DC=corp,DC=example', 'ldap'],
    claim: ['Token claim', 'groups', 'oidc'],
    email_domain: ['E-mail domain', 'corp.example', ''],
  };
  const ruleType = (r) => Object.keys(RULE_TYPES).find((k) => r[k]) || '';
  const ruleValue = (r) => { const t = ruleType(r); return t === 'claim' ? r.claim + ' ∋ ' + (r.values || []).join(', ') : r[t]; };

  function roleBoxes(roles, selected, disabled) {
    return h('div', { class: 'chips' }, roles.map((r) => h('label', { style: 'margin-right:10px' },
      h('input', { type: 'checkbox', value: r.name, checked: selected.includes(r.name), disabled }), ' ' + r.name)));
  }
  const checkedRoles = (el) => Array.from(el.querySelectorAll('input:checked')).map((i) => i.value);
  const lockOr = (s, text) => (s && s.locked ? lock() : h('span', { class: 'dim', style: 'font-size:12px' }, s && s.source === 'ui' ? 'set in the UI' : text || 'default'));

  async function provisioning(holder) {
    const [p, roles] = await Promise.all([A.api('GET', '/admin/provisioning'), A.api('GET', '/admin/roles')]);
    const get = (k) => p.settings.find((s) => s.key === k) || { value: null };
    const prov = p.external, pname = p.external_name;
    const apS = get('auth.auto_provision'), ap = JSON.parse(JSON.stringify(apS.value || { mode: 'off', roles: ['user'], rules: [] }));
    ap.rules = ap.rules || []; ap.roles = ap.roles || ['user'];
    const locked = !!apS.locked;
    const save = async (key, value) => { try { await A.api('PUT', '/admin/settings/' + encodeURIComponent(key), { value }); A.clear(holder); await provisioning(holder); } catch (x) { fail(x); } };

    // New accounts
    const mode = h('select', { disabled: locked }, [['off', 'Off: an admin approves every new person'], ['all', 'Everyone ' + pname + ' accepts'], ['rules', 'By rules (first match wins)']]
      .map(([v, l]) => h('option', { value: v, selected: ap.mode === v }, l)));
    const defRoles = roleBoxes(roles, ap.roles, locked);
    const rulesBox = h('div', {});
    const warn = h('div', { class: 'abanner', style: 'margin:8px 0' }, A.icon('alert'),
      h('span', {}, 'Everyone ' + pname + ' accepts gets an account. ' + (prov === 'ldap' ? 'Narrow it with base_dn and user_filter in the config file.' : 'Narrow it with the app assignment at the identity provider.')));
    const drawRules = () => {
      A.clear(rulesBox);
      const t = h('table', { class: 't' }, h('tr', {}, ['#', 'Rule', 'Matches', 'Roles', ''].map((x) => h('th', {}, x))));
      ap.rules.forEach((r, i) => {
        const t2 = ruleType(r), foreign = RULE_TYPES[t2] && RULE_TYPES[t2][2] && RULE_TYPES[t2][2] !== prov;
        const mv = (d) => { const j = i + d; if (j < 0 || j >= ap.rules.length) return; [ap.rules[i], ap.rules[j]] = [ap.rules[j], ap.rules[i]]; drawRules(); };
        t.append(h('tr', {}, h('td', {}, String(i + 1)), h('td', {}, h('b', {}, r.name || (RULE_TYPES[t2] || [t2])[0]), foreign ? h('div', { class: 'err', style: 'font-size:11px' }, 'ignored: not a ' + pname + ' rule') : null),
          h('td', {}, h('span', { class: 'dim' }, (RULE_TYPES[t2] || [t2])[0] + ' '), h('code', {}, ruleValue(r))), h('td', {}, (r.roles || []).join(', ')),
          h('td', { class: 'r', style: 'white-space:nowrap' }, h('button', { class: 'btn sm', disabled: locked || i === 0, title: 'Up', on: { click: () => mv(-1) } }, '↑'), ' ',
            h('button', { class: 'btn sm', disabled: locked || i === ap.rules.length - 1, title: 'Down', on: { click: () => mv(1) } }, '↓'), ' ',
            h('button', { class: 'btn sm', disabled: locked, on: { click: () => editRule(i) } }, 'Edit'), ' ',
            h('button', { class: 'btn sm', disabled: locked, on: { click: () => { ap.rules.splice(i, 1); drawRules(); } } }, A.icon('trash')))));
      });
      rulesBox.append(ap.rules.length ? t : h('p', { class: 'dim' }, 'No rules yet.'),
        h('button', { class: 'btn sm', disabled: locked, on: { click: () => editRule(-1) } }, A.icon('plus'), ' Add rule'));
    };
    const editRule = (i) => {
      const r = i >= 0 ? ap.rules[i] : { roles: ['user'] };
      const types = Object.keys(RULE_TYPES).filter((k) => !RULE_TYPES[k][2] || RULE_TYPES[k][2] === prov);
      const name = h('input', { type: 'text', value: r.name || '', style: 'width:100%', placeholder: 'e.g. Network admins' });
      const type = h('select', {}, types.map((k) => h('option', { value: k, selected: ruleType(r) === k }, RULE_TYPES[k][0])));
      const val = h('input', { type: 'text', style: 'width:100%' });
      const vals = h('input', { type: 'text', style: 'width:100%', value: (r.values || []).join(', '), placeholder: 'comma-separated, any match (group IDs or names, role values…)' });
      const valsRow = h('div', {}, h('label', { class: 'field' }, 'Allowed values'), vals);
      const rb = roleBoxes(roles, r.roles || [], false);
      const sync = () => { const t2 = type.value; val.placeholder = RULE_TYPES[t2][1]; val.value = r[t2] || (ruleType(r) ? '' : ''); valsRow.style.display = t2 === 'claim' ? '' : 'none'; };
      type.addEventListener('change', sync); sync();
      if (ruleType(r)) val.value = r[ruleType(r)];
      A.modal({ title: i >= 0 ? 'Edit rule' : 'New rule', body: h('div', {}, h('label', { class: 'field' }, 'Name (optional)'), name, h('label', { class: 'field' }, 'Matches when'), type,
        h('label', { class: 'field' }, 'Value'), val, valsRow, h('label', { class: 'field' }, 'Give these roles'), rb),
      buttons: [{ label: 'Cancel', link: true }, { label: 'OK', primary: true, onClick: (close) => {
        const nr = { roles: checkedRoles(rb) };
        if (name.value.trim()) nr.name = name.value.trim();
        nr[type.value] = val.value.trim();
        if (type.value === 'claim') nr.values = vals.value.split(',').map((x) => x.trim()).filter(Boolean);
        if (i >= 0) ap.rules[i] = nr; else ap.rules.push(nr);
        close(); drawRules(); return true;
      } }] });
    };
    const show = () => { rulesBox.style.display = mode.value === 'rules' ? '' : 'none'; defWrap.style.display = mode.value === 'all' ? '' : 'none'; warn.style.display = mode.value === 'all' ? '' : 'none'; };
    const defWrap = h('div', {}, h('label', { class: 'field' }, 'Roles for new accounts'), defRoles);
    mode.addEventListener('change', show);
    drawRules();
    const reqS = get('auth.access_requests');
    const reqBox = h('input', { type: 'checkbox', checked: reqS.value !== false, disabled: !!reqS.locked });
    holder.append(h('div', { class: 'panel', style: 'max-width:none' },
      h('div', { class: 'setting' + (locked ? ' locked' : '') }, h('div', { class: 'sl' }, h('b', {}, 'Auto-provisioning'),
        h('span', {}, 'People ' + pname + ' signs in, but who have no account yet. Rules are applied once, when the account is created.'), h('span', { class: 'mono', style: 'display:block;font-size:11px' }, 'auth.auto_provision')),
      h('div', { class: 'sv' }, mode, lockOr(apS))),
      warn, defWrap, rulesBox,
      h('div', { style: 'margin-top:10px' }, h('button', { class: 'btn primary', disabled: locked, on: { click: () => save('auth.auto_provision', { mode: mode.value, roles: checkedRoles(defRoles).length ? checkedRoles(defRoles) : ['user'], rules: ap.rules }) } }, 'Save auto-provisioning')),
      h('div', { class: 'setting' + (reqS.locked ? ' locked' : ''), style: 'margin-top:14px' }, h('div', { class: 'sl' }, h('b', {}, 'Access requests'),
        h('span', {}, 'People without an account (and not auto-provisioned) can ask for access. Off: they are told to ask an administrator.'), h('span', { class: 'mono', style: 'display:block;font-size:11px' }, 'auth.access_requests')),
      h('div', { class: 'sv' }, h('label', {}, reqBox, ' Allow requests'), lockOr(reqS)),
      h('div', {}, h('button', { class: 'btn sm primary', disabled: !!reqS.locked, on: { click: () => save('auth.access_requests', reqBox.checked) } }, 'Save')))));
    show();

    // SCIM
    const sc = p.scim, scP = h('div', { class: 'panel', style: 'max-width:none' });
    holder.append(h('h3', {}, 'SCIM provisioning'), scP);
    if (!sc.enabled) scP.append(h('p', { class: 'dim' }, 'Not configured. Set auth.scim.token_file in the config file to let the identity provider push accounts and groups.'));
    else {
      const c = (t) => h('code', {}, t);
      scP.append(h('div', { class: 'kv2' }, [['Endpoint', c(sc.endpoint)], ['Token file', c(sc.token_file)], ['Last request', sc.last_request ? A.since(sc.last_request) : 'none yet'],
        ['Accounts', sc.users + ' managed · ' + sc.deprovisioned + ' deprovisioned'], ['Groups', String(sc.groups)]].map(([k, v]) => [h('span', { class: 'dim' }, k), h('span', {}, v)])));
      const grS = get('scim.group_roles'), gl = !!grS.locked, map = JSON.parse(JSON.stringify(grS.value || []));
      const mapBox = h('div', {});
      const drawMap = () => {
        A.clear(mapBox);
        const t = h('table', { class: 't' }, h('tr', {}, ['SCIM group (name or externalId)', 'Roles', ''].map((x) => h('th', {}, x))));
        map.forEach((m, i) => {
          const g = h('input', { type: 'text', value: m.group, style: 'width:260px', disabled: gl });
          g.addEventListener('input', () => { m.group = g.value; });
          const rb = roleBoxes(roles, m.roles, gl);
          rb.addEventListener('change', () => { m.roles = checkedRoles(rb); });
          t.append(h('tr', {}, h('td', {}, g), h('td', {}, rb), h('td', { class: 'r' }, h('button', { class: 'btn sm', disabled: gl, on: { click: () => { map.splice(i, 1); drawMap(); } } }, A.icon('trash')))));
        });
        mapBox.append(map.length ? t : h('p', { class: 'dim' }, 'No mappings: roles of SCIM accounts are managed here in Airlock.'),
          h('button', { class: 'btn sm', disabled: gl, on: { click: () => { map.push({ group: '', roles: ['user'] }); drawMap(); } } }, A.icon('plus'), ' Add mapping'), ' ',
          h('button', { class: 'btn sm primary', disabled: gl, on: { click: () => save('scim.group_roles', map.filter((m) => m.group.trim())) } }, 'Save mapping'), ' ', lockOr(grS, ''));
      };
      drawMap();
      scP.append(h('h4', {}, 'Group → roles'), h('p', { class: 'dim', style: 'font-size:12px' }, 'A SCIM account in a mapped group gets exactly the mapped roles (locked in Users & roles). Leaving all mapped groups gives the default roles back.'), mapBox);
    }

    // Directory sync
    if (p.ldap_sync) {
      const ds = h('div', { class: 'panel', style: 'max-width:none' });
      holder.append(h('h3', {}, 'Directory sync'), ds);
      ds.append(h('p', { class: 'dim', style: 'font-size:12px' }, 'Disables ' + pname + ' accounts whose directory entry is gone or disabled (this also ends their sessions and SSH key logins), and re-enables accounts it disabled when the entry is active again. A run that would disable more than max(5, 10 %) of the accounts is refused.'),
        settingRow('auth.ldap_sync.interval', 'Interval', '"0" turns the sync off.', 'duration'));
      const runs = p.ldap_sync.runs;
      const t = h('table', { class: 't' }, h('tr', {}, ['Run', 'Result', 'Checked', 'Disabled', 'Re-enabled', ''].map((x) => h('th', {}, x))));
      for (const r of runs) {
        t.append(h('tr', {}, h('td', {}, A.since(r.started_at)), h('td', {}, h('span', { class: r.result === 'ok' ? 'ok' : 'err' }, '● ' + r.result)), h('td', {}, String(r.checked)),
          h('td', {}, String(r.disabled)), h('td', {}, String(r.reenabled)), h('td', { class: 'dim', style: 'font-size:12px' }, r.detail || '')));
      }
      ds.append(runs.length ? t : h('p', { class: 'dim' }, 'No runs yet.'),
        h('button', { class: 'btn sm', on: { click: async (ev) => { ev.target.disabled = true; try { await A.api('POST', '/admin/provisioning/ldap-sync'); } catch (x) { fail(x); } A.clear(holder); await provisioning(holder); } } }, 'Run now'));
    }
  }

  // ---------------------------------------------------------------- image catalogue
  // Work item 07 (C3/C4): discovered tags, rules with a dry run, detected vs overridden metadata. Plain forms only;
  // the approved catalogue design is built in work item 08.
  const FIELDS = [['description', 'Description'], ['tools', 'Tools (comma separated)'], ['group', 'Group'], ['version', 'Version'], ['source_url', 'Source URL'], ['docs_url', 'Docs URL']];
  async function images() {
    const [list, roles, regs] = await Promise.all([A.api('GET', '/admin/images'), A.api('GET', '/admin/roles'), A.api('GET', '/admin/registries')]);
    const regList = regs.registries.map((r) => r.key + ' (' + r.ref_prefix + (r.status && r.status !== 'ok' ? ', ' + r.status : '') + ')').join(', ');
    body.append(h('h2', {}, 'Image catalogue'), h('p', { class: 'lead' }, 'Airlock never builds images; it pulls approved images from the named registries (' + (regList || 'none configured') + '). An image is a registry plus a path. New tags are discovered on a schedule; rules approve and deprecate them, and every automatic change is audited. Deprecated tags reach end of life after the grace period; their local image is removed once no session uses it.'),
      h('div', { class: 'panel' }, settingRow('catalogue.discovery_interval', 'Tag discovery interval', 'How often new tags are listed, e.g. 15m; 0 = off. Docker Hub: at most hourly.', 'duration', { placeholder: '15m' })),
      h('div', { style: 'margin-bottom:12px;display:flex;gap:8px' },
        h('button', { class: 'btn', on: { click: () => A.api('POST', '/admin/images/check').then(() => A.toast('chk', { kind: 'info', title: 'Checking all images', text: 'Discovery, digests and EOL cleanup run in the background.' })) } }, A.icon('restart'), ' Check all now'),
        h('button', { class: 'btn primary', disabled: !regs.registries.length, on: { click: () => editImage({ name: '', registry: (regs.registries[0] || {}).key, path: '', description: '', tools: [], roles: [], approved: true, overrides: [] }, roles, regs.registries, true) } }, A.icon('plus'), ' Add image')));
    const inbox = await A.api('GET', '/admin/discovered');
    if (inbox.length) body.append(h('p', { class: 'dim' }, inbox.length + ' discovered tag(s) wait for a decision across all images.'));
    for (const im of list) body.append(imagePanel(im, roles, regs.registries));
  }
  function imagePanel(im, roles, registries) {
    const ro = im.managed_by === 'config';
    const tagApi = (t, action, tracked) => A.api('POST', '/admin/images/' + im.name + '/tags/' + encodeURIComponent(t.tag) + '/' + action, tracked ? { tracked: true } : undefined).then(render, fail);
    const disc = im.tags.filter((t) => t.state === 'discovered'), appr = im.tags.filter((t) => t.state === 'approved');
    const dt = h('table', { class: 't' }, h('tr', {}, ['Discovered tag', 'Version', 'Pushed', 'Why it waits', ''].map((x) => h('th', {}, x))));
    for (const t of disc) {
      dt.append(h('tr', {}, h('td', { class: 'mono' }, t.tag), h('td', {}, t.version || '-'), h('td', {}, t.published_at ? A.since(t.published_at) : '-'), h('td', { class: 'dim' }, t.wait_reason),
        h('td', { class: 'r' }, h('button', { class: 'btn sm primary', disabled: ro, on: { click: () => tagApi(t, 'approve') } }, 'Approve'), ' ',
          h('button', { class: 'btn sm', disabled: ro, title: 'Approve and add it to the tracked moving tags', on: { click: () => tagApi(t, 'approve', true) } }, 'Approve as tracked'), ' ',
          h('button', { class: 'btn sm', disabled: ro, on: { click: () => tagApi(t, 'ignore') } }, 'Ignore'))));
    }
    const tt = h('table', { class: 't' }, h('tr', {}, ['Tag', 'Version', 'Digest', 'Pushed', 'Status', 'How', 'End of life', 'In use', ''].map((x) => h('th', {}, x))));
    for (const t of appr) {
      const eol = h('input', { type: 'date', value: t.eol || '', disabled: ro });
      const st = t.end_of_life ? h('span', { class: 'badge err' }, 'end of life') : t.deprecated ? h('span', { class: 'badge warn' }, 'deprecated') : h('span', { class: 'badge' }, 'approved' + (t.moving ? ' · moving' : ''));
      tt.append(h('tr', {}, h('td', { class: 'mono' }, t.tag), h('td', {}, t.version || '-'), h('td', { class: 'mono', title: t.digest }, t.digest ? A.short(t.digest) : '-'),
        h('td', {}, t.published_at ? A.since(t.published_at) : '-'), h('td', {}, st), h('td', { class: 'dim', style: 'font-size:12px;max-width:260px' }, t.hint || ''),
        h('td', {}, eol), h('td', {}, String(t.in_use)),
        h('td', { class: 'r' }, h('button', { class: 'btn sm', disabled: ro, on: { click: () => saveTag(im.name, Object.assign({}, t, { deprecated: !t.deprecated, eol: '' })) } }, t.deprecated ? 'Undeprecate' : 'Deprecate'), ' ',
          h('button', { class: 'btn sm', disabled: ro, title: 'Save the end-of-life date', on: { click: () => saveTag(im.name, Object.assign({}, t, { eol: eol.value })) } }, 'Save EOL'), ' ',
          h('button', { class: 'btn sm', disabled: ro, title: 'Un-approve (ignored; rules leave it alone)', on: { click: () => saveTag(im.name, Object.assign({}, t, { approved: false, eol: eol.value })) } }, 'Unapprove'), ' ',
          h('button', { class: 'btn sm', disabled: ro, on: { click: () => A.api('DELETE', '/admin/images/' + im.name + '/tags/' + encodeURIComponent(t.tag)).then(render, fail) } }, A.icon('trash')))));
    }
    const newTag = h('input', { type: 'text', placeholder: 'tag, e.g. 1.2', disabled: ro, style: 'width:120px' });
    const meta = h('div', { class: 'dim', style: 'font-size:12px;margin:4px 0' }, 'Metadata: ' + im.metadata_source + (im.overrides.length ? ' (overridden: ' + im.overrides.join(', ') + ')' : '') +
      (im.detected_from ? ' · labels read from ' + im.detected_from : '') + (im.version ? ' · version ' + im.version : '') + (im.group ? ' · group ' + im.group : '') +
      (im.source_url ? ' · source ' + im.source_url : '') + (im.docs_url ? ' · docs ' + im.docs_url : ''));
    const check = h('div', { class: 'dim', style: 'font-size:12px;margin:4px 0' }, (im.discovery ? 'Discovery: ' + (im.checked_at ? 'checked ' + A.since(im.checked_at) + ', ' + im.registry_tags + ' tags in the registry' : 'not checked yet') +
      (im.ignored ? ' · ' + im.ignored + ' ignored' : '') + (im.check_error ? ' · error: ' + im.check_error : '') : 'Discovery off (config image without rules)') + ' · Rules: ' + (im.rules_summary || 'none'));
    return h('div', { class: 'panel' },
      h('div', { style: 'display:flex;align-items:center;gap:10px;flex-wrap:wrap' }, h('b', { class: 'mono', style: 'font-size:16px' }, im.name), h('span', { class: 'badge', title: 'Registry' }, im.registry), h('span', { class: 'dim mono' }, im.repository || im.path),
        im.approved ? null : h('span', { class: 'badge err' }, 'not approved'), im.roles.length ? h('span', { class: 'badge' }, 'only for: ' + im.roles.join(', ')) : null, managed(im.managed_by),
        h('span', { style: 'flex:1' }),
        h('button', { class: 'btn sm', disabled: !im.discovery, on: { click: (ev) => { ev.target.disabled = true; A.api('POST', '/admin/images/' + im.name + '/check').then(render, fail); } } }, A.icon('restart'), ' Check now'),
        h('button', { class: 'btn sm', on: { click: () => editRules(im) } }, 'Rules…'),
        h('button', { class: 'btn sm', disabled: ro, on: { click: () => editImage(im, roles, registries, false) } }, 'Edit'),
        h('button', { class: 'btn sm', disabled: ro, on: { click: async () => { if (await A.confirm('Remove ' + im.name + ' from the catalogue?', ['Running sessions are not affected.'], 'Remove', { danger: true })) A.api('DELETE', '/admin/images/' + im.name).then(render, fail); } } }, A.icon('trash'))),
      h('p', { style: 'margin:6px 0' }, im.description), im.tools.length ? h('div', { class: 'chips' }, im.tools.map((x) => h('span', {}, x))) : null, meta, check,
      disc.length ? dt : null, tt,
      ro ? null : h('div', { class: 'formrow', style: 'margin-top:8px' }, newTag, h('button', { class: 'btn sm', on: { click: () => saveTag(im.name, { tag: newTag.value.trim(), approved: true, deprecated: false, eol: '' }) } }, A.icon('plus'), ' Add tag')));
  }
  const saveTag = (img, t) => A.api('PUT', '/admin/images/' + img + '/tags/' + encodeURIComponent(t.tag), t).then(render, fail);

  // A plain rules form (Q40/Q41) with a dry run. Saving applies the same plan the dry run shows.
  async function editRules(im) {
    const v = await A.api('GET', '/admin/images/' + im.name + '/rules');
    const r = v.rules || v.defaults;
    const on = h('input', { type: 'checkbox', checked: !!v.rules, disabled: v.locked });
    const preset = h('select', { disabled: v.locked }, ['x.y', 'x.y.z', 'YYYY.MM', 'custom'].map((p) => h('option', { value: p, selected: r.release_preset === p }, p)));
    const pattern = h('input', { type: 'text', value: r.release_pattern, disabled: v.locked, style: 'width:220px' });
    preset.addEventListener('change', () => { if (v.presets[preset.value]) pattern.value = v.presets[preset.value]; });
    const auto = h('input', { type: 'checkbox', checked: r.auto_approve, disabled: v.locked });
    const tracked = h('input', { type: 'text', value: (r.tracked || []).join(', '), disabled: v.locked, style: 'width:220px' });
    const ignore = h('input', { type: 'text', value: r.ignore_pattern, disabled: v.locked, style: 'width:220px' });
    const keep = h('input', { type: 'number', value: r.keep_newest, min: 0, disabled: v.locked, style: 'width:70px' });
    const older = h('input', { type: 'number', value: r.older_than_days, min: 0, disabled: v.locked, style: 'width:70px' });
    const eolDays = h('input', { type: 'number', value: r.eol_days, min: 1, disabled: v.locked, style: 'width:70px' });
    const out = h('pre', { class: 'mono', style: 'font-size:12px;white-space:pre-wrap;min-height:2em' });
    const rules = () => (on.checked ? { release_preset: preset.value, release_pattern: pattern.value, auto_approve: auto.checked, tracked: tracked.value.split(',').map((x) => x.trim()).filter(Boolean),
      ignore_pattern: ignore.value, keep_newest: Number(keep.value) || 0, older_than_days: Number(older.value) || 0, eol_days: Number(eolDays.value) || 30 } : null);
    const showPlan = (p) => {
      const by = (a) => p.changes.filter((c) => c.action === a).map((c) => c.tag + (c.eol ? ' (EOL ' + c.eol + ')' : '')).join(' ') || '-';
      out.textContent = 'approve: ' + by('approve') + '\ndeprecate: ' + by('deprecate') + '\nignore: ' + by('ignore') + '   unignore: ' + by('unignore') +
        '\nstays approved: ' + (p.stays_approved.join(' ') || '-') + '\nstays discovered: ' + (p.stays_discovered.map((w) => w.tag).join(' ') || '-') + '\nignored: ' + p.ignored + ' of ' + p.total + ' tags';
    };
    const row = (label, ...els) => h('div', { class: 'formrow', style: 'margin:4px 0' }, h('span', { style: 'width:150px;display:inline-block' }, label), ...els);
    A.modal({ title: 'Rules · ' + im.name, wide: true, body: h('div', {}, v.locked ? h('p', {}, lock(), ' Rules of config images are set in the config file.') : null,
      row('Rules', h('label', {}, on, ' this image has rules (off = manual image)')),
      row('Release tags', preset, pattern, h('label', {}, auto, ' auto-approve')),
      row('Tracked moving tags', tracked), row('Ignore pattern', ignore, h('span', { class: 'dim' }, ' never listed as discovered')),
      row('Keep newest', keep, h('span', { class: 'dim' }, ' release tags (0 = off)')), row('Older than', older, h('span', { class: 'dim' }, ' days (0 = off)')),
      row('End of life', eolDays, h('span', { class: 'dim' }, ' days after deprecation · tracked tags are never deprecated')),
      h('p', { class: 'dim', style: 'font-size:12px' }, 'Registry defaults (' + v.defaults_source + '): ' + (v.defaults ? JSON.stringify(v.defaults) : '-')), h('b', {}, 'Dry run'), out),
    buttons: [{ label: 'Cancel', link: true },
      { label: 'Dry run', onClick: async () => { try { showPlan(await A.api('POST', '/admin/images/' + im.name + '/rules/dry-run', { rules: rules() })); } catch (e) { out.textContent = A.errText(e); } return true; } },
      { label: 'Save rules', primary: true, onClick: async (close) => { if (v.locked) return true; try { const res = await A.api('PUT', '/admin/images/' + im.name + '/rules', { rules: rules() }); showPlan(res.plan); close(); render(); } catch (e) { out.textContent = A.errText(e); } return true; } }] });
  }

  // Add/edit an image. Values typed while the field is detected are only used when "override" is ticked; a field
  // with nothing detected is a manual value. "Detect" reads the labels from the registry (no pull).
  function editImage(im, roles, registries, create) {
    const name = h('input', { type: 'text', value: im.name, disabled: !create, style: 'width:100%' });
    const reg = h('select', { style: 'width:100%' }, registries.map((r) => h('option', { value: r.key, selected: r.key === im.registry }, r.key + ' — ' + r.ref_prefix)));
    const path = h('input', { type: 'text', value: im.path, placeholder: 'e.g. airlock/ansible', style: 'width:100%' });
    const ref = h('div', { class: 'dim mono', style: 'font-size:12px;margin-top:4px' });
    const showRef = () => { const r = registries.find((x) => x.key === reg.value); ref.textContent = r ? r.ref_prefix + (path.value.trim() || '<path>') : ''; };
    reg.addEventListener('change', showRef); path.addEventListener('input', showRef); showRef();
    let detected = im.detected || { labels: {} };
    const inputs = {}, ovs = {}, hints = {};
    const fieldVal = (src, f) => (f === 'tools' ? (src.tools || []).join(', ') : src[f] || '');
    const rowsBox = h('div', {});
    for (const [f, label] of FIELDS) {
      inputs[f] = h('input', { type: 'text', value: fieldVal(im, f), style: 'width:100%' });
      ovs[f] = h('input', { type: 'checkbox', checked: (im.overrides || []).includes(f) });
      hints[f] = h('div', { class: 'dim', style: 'font-size:11px' });
      rowsBox.append(h('label', { class: 'field' }, label, ' ', h('span', { style: 'font-weight:normal' }, ovs[f], ' override')), inputs[f], hints[f]);
    }
    const showDetected = () => { for (const [f] of FIELDS) { const lbl = (detected.labels || {})[f]; hints[f].textContent = lbl ? '● detected from ' + lbl + ': ' + fieldVal(detected, f) : '— no label (manual value)'; } };
    showDetected();
    const tagsInfo = h('div', { class: 'dim', style: 'font-size:12px' });
    let approveTags;
    const detect = async () => {
      tagsInfo.textContent = 'detecting…';
      try {
        const d = await A.api('POST', '/admin/images/detect', { registry: reg.value, path: path.value.trim() });
        detected = d.detected;
        for (const [f] of FIELDS) if (!ovs[f].checked && (detected.labels || {})[f]) inputs[f].value = fieldVal(detected, f);
        showDetected();
        approveTags = d.tags.filter((t) => t.result === 'approve').map((t) => t.tag);
        tagsInfo.textContent = d.tags_total + ' tags in the registry (' + d.ignored + ' ignored) · labels read from ' + d.tag + ' · approved when added: ' + (approveTags.join(' ') || 'none') + ' · rules: ' + d.rules_source;
      } catch (e) { tagsInfo.textContent = A.errText(e); }
    };
    const appr = h('input', { type: 'checkbox', checked: im.approved });
    const rboxes = roles.map((r) => h('label', { style: 'margin-right:10px' }, h('input', { type: 'checkbox', value: r.name, checked: im.roles.includes(r.name) }), ' ' + r.name));
    A.modal({ title: create ? 'Add image' : 'Edit ' + im.name, wide: true, body: h('div', {}, h('label', { class: 'field' }, 'Name (as users see it)'), name, h('label', { class: 'field' }, 'Registry'), reg, h('label', { class: 'field' }, 'Path in the registry (without tag)'), path, ref,
      h('div', { style: 'margin:8px 0' }, h('button', { class: 'btn sm', on: { click: detect } }, 'Detect labels and tags'), ' ', tagsInfo), rowsBox,
      h('label', { class: 'field' }, 'Restrict to roles (none = everyone)'), h('div', {}, rboxes), h('label', { class: 'field' }, 'Approval'), h('label', {}, appr, ' approved'),
      create ? h('p', { class: 'dim', style: 'font-size:12px' }, 'New images start from the registry\'s rule defaults (edit them with Rules… afterwards). Tags the rules approve, or latest, are approved when the image is added.') : null),
    buttons: [{ label: 'Cancel', link: true }, { label: 'Save', primary: true, onClick: async (close) => {
      const b = { name: name.value.trim(), registry: reg.value, path: path.value.trim(), roles: rboxes.map((x) => x.querySelector('input')).filter((i) => i.checked).map((i) => i.value), approved: appr.checked,
        overrides: FIELDS.map(([f]) => f).filter((f) => ovs[f].checked) };
      for (const [f] of FIELDS) b[f] = f === 'tools' ? inputs[f].value.split(',').map((x) => x.trim()).filter(Boolean) : inputs[f].value.trim();
      if (create && approveTags) b.approve_tags = approveTags;
      try { await A.api(create ? 'POST' : 'PUT', create ? '/admin/images' : '/admin/images/' + im.name, b); close(); render(); } catch (e) { fail(e); }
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
        h('td', { style: 'width:30%' }, h('div', { class: 'hbar' + (p >= 90 ? ' full' : '') }, h('i', { style: 'width:' + p + '%' }))), h('td', {}, r.measured_at ? A.since(r.measured_at) : '-')); }))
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

  window.addEventListener('hashchange', () => { current = section(); render(); });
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
