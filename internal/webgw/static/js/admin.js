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
        h('td', {}, u.roles.join(', ')), h('td', {}, u.disabled ? h('span', { class: 'badge err' }, 'disabled') : h('span', { class: 'badge' }, 'active')),
        h('td', {}, String(u.active_sessions)), h('td', {}, String(u.keys)),
        h('td', {}, A.gib(u.home_used) + ' / ' + A.quota(u.home_quota)), h('td', {}, u.last_login_at ? A.since(u.last_login_at) : 'never'), h('td', {}, managed(u.managed_by)),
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
    body.append(h('h3', {}, 'SSH keys'), h('div', { class: 'panel' }, settingRow('keys.max_per_user', 'Max SSH keys per user', 'Default 10. Existing keys above a lowered limit are kept.', 'int')));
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
          h('td', {}, t.published_at ? A.since(t.published_at) : '-'),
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
