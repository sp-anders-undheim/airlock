/* All settings… (UX §3, not mocked up: a minimal page in the approved style). Prefs are per user and shared with
   SSH (Q22 PoC default). Copy-on-select and paste behaviour are per browser (localStorage). */
'use strict';
(function () {
  const A = window.Airlock, h = A.h;
  const nav = A.$('#pnav'), body = A.$('#pbody');
  const sections = [['appearance', 'Appearance', 'palette'], ['terminal', 'Terminal', 'terminal'], ['keys', 'Keys', 'sliders'], ['sshkeys', 'SSH keys', 'key'], ['account', 'Account', 'user']];
  let current = (location.hash || '#appearance').slice(1);
  // Back from a full-page OIDC step-up ("Continue in this tab"): show SSH keys and open "New key".
  let openNewKey = current === 'sshkeys-new';
  if (openNewKey) { current = 'sshkeys'; history.replaceState(null, '', '#sshkeys'); }
  const themes = [
    ['default', 'Default', 'your terminal colours + cyan', ['#1b1f24', '#22272e', '#39c5cf', '#3fb950']],
    ['solarized', 'Solarized', 'dark, calm blue and yellow', ['#002b36', '#073642', '#268bd2', '#b58900']],
    ['nord', 'Nord', 'cool arctic blues', ['#2e3440', '#3b4252', '#88c0d0', '#a3be8c']],
    ['gruvbox', 'Gruvbox', 'warm retro browns', ['#282828', '#3c3836', '#fabd2f', '#fe8019']],
    ['dracula', 'Dracula', 'purple and pink', ['#282a36', '#44475a', '#bd93f9', '#ff79c6']],
    ['monochrome', 'Monochrome', 'no colour (as with NO_COLOR)', ['#1a1a1a', '#2c2c2c', '#e8e8e8', '#9a9a9a']],
  ];
  const prefixes = [['C-g', 'Ctrl-g', 'default · same key on every layout', true], ['C-t', 'Ctrl-t', 'rarely used (transpose chars)', true],
    ['C-\\', 'Ctrl-\\', 'needs AltGr on Nordic keyboards', true], ['C-o', 'Ctrl-o', 'clashes with nano \'save\'', true],
    ['C-a', 'Ctrl-a', 'blocked: bash line start, screen', false], ['C-b', 'Ctrl-b', 'blocked: tmux', false],
    ['C-p', 'Ctrl-p', 'blocked: Docker, bash history', false], ['C-]', 'Ctrl-]', 'blocked: telnet escape', false]];

  async function setPref(p) {
    try { A.me.prefs = Object.assign(A.me.prefs, await A.api('PUT', '/prefs', p)); if (p.theme) A.applyTheme(p.theme); A.updateHeader(); render(); }
    catch (e) { A.alert('Can\'t save', A.errText(e)); }
  }

  function renderNav() {
    A.clear(nav).append(h('div', { class: 'pt' }, 'All settings'));
    for (const [id, label, icon] of sections) nav.append(h('a', { href: '#' + id, class: id === current ? 'active' : '', on: { click: () => { current = id; render(); } } }, A.icon(icon), label));
    nav.append(h('div', { class: 'pt', style: 'margin-top:16px' }, 'Go to'), h('a', { href: '/' }, A.icon('home'), 'Home'), h('a', { href: '/workspace' }, A.icon('terminal'), 'Workspace'));
  }

  function render() {
    renderNav();
    A.clear(body);
    const p = A.me.prefs;
    if (current === 'appearance') {
      body.append(h('h2', {}, 'Appearance'), h('p', { class: 'lead' }, 'The theme is saved for your account and shared with the SSH menu (Options › Appearance). Rich or Muted accents only apply to the SSH menu.'));
      const grid = h('div', { class: 'themes' });
      for (const [id, label, desc, sw] of themes) {
        grid.append(h('button', { class: 'themecard' + (p.theme === id ? ' active' : ''), on: { click: () => setPref({ theme: id }) } },
          h('b', {}, (p.theme === id ? '● ' : '') + label), h('div', { class: 'sw' }, sw.map((c) => h('i', { style: 'background:' + c }))), h('div', { class: 'dim', style: 'font-size:12px' }, desc)));
      }
      body.append(h('div', { class: 'panel' }, grid));
      body.append(h('div', { class: 'panel' }, h('div', { class: 'setting' }, h('div', { class: 'sl' }, h('b', {}, 'SSH accents'), h('span', {}, 'Rich: coloured frames and bars. Muted: colour only on keys and states.')),
        h('div', { class: 'sv' }, ['rich', 'muted'].map((a) => h('label', {}, h('input', { type: 'radio', name: 'accent', checked: p.accent === a, on: { change: () => setPref({ accent: a }) } }), ' ' + a[0].toUpperCase() + a.slice(1)))), h('span', {}))));
    } else if (current === 'terminal') {
      body.append(h('h2', {}, 'Terminal'), h('p', { class: 'lead' }, 'Settings for the web terminal.'));
      const fs = h('select', { on: { change: (e) => setPref({ font_size: Number(e.target.value) }) } }, [10, 11, 12, 13, 14, 15, 16, 18, 20, 22, 24].map((n) => h('option', { value: n, selected: p.font_size === n }, n + ' px')));
      const cos = h('input', { type: 'checkbox', checked: localStorage.getItem('airlock.copyOnSelect') === '1', on: { change: (e) => localStorage.setItem('airlock.copyOnSelect', e.target.checked ? '1' : '0') } });
      body.append(h('div', { class: 'panel' },
        h('div', { class: 'setting' }, h('div', { class: 'sl' }, h('b', {}, 'Font size'), h('span', {}, 'Saved for your account.')), h('div', { class: 'sv' }, fs), h('span', {})),
        h('div', { class: 'setting' }, h('div', { class: 'sl' }, h('b', {}, 'Copy on select'), h('span', {}, 'Selecting text copies it to the clipboard (this browser).')), h('div', { class: 'sv' }, h('label', {}, cos, ' enabled')), h('span', {})),
        h('div', { class: 'setting' }, h('div', { class: 'sl' }, h('b', {}, 'Paste'), h('span', {}, 'Use your browser\'s paste (Ctrl+Shift+V or Ctrl+V / ⌘V). Multi-line pastes are sent as bracketed paste when the shell asks for it.')), h('div', { class: 'sv dim' }, 'browser default'), h('span', {}))));
    } else if (current === 'keys') {
      body.append(h('h2', {}, 'Keys'), h('p', { class: 'lead' }, 'Keyboard shortcuts for the web UI and the SSH detach prefix.'));
      const pal = h('select', { on: { change: (e) => setPref({ palette_key: e.target.value }) } }, h('option', { value: 'ctrl+shift+space', selected: p.palette_key === 'ctrl+shift+space' }, 'Ctrl+Shift+Space (default)'),
        h('option', { value: 'ctrl+shift+l', selected: p.palette_key === 'ctrl+shift+l' }, 'Ctrl+Shift+L'));
      const tbl = h('table', { class: 't' }, prefixes.map(([id, name, note, ok]) => h('tr', {}, h('td', {}, ok ? h('input', { type: 'radio', name: 'prefix', checked: p.prefix === id, on: { change: () => setPref({ prefix: id }) } }) : h('span', { class: 'dim' }, '–')),
        h('td', {}, h('kbd', {}, name)), h('td', { class: ok ? '' : 'dim' }, note))));
      body.append(h('div', { class: 'panel' }, h('div', { class: 'setting' }, h('div', { class: 'sl' }, h('b', {}, 'Command palette'), h('span', {}, 'Only the Shift combination is intercepted, so Ctrl+Space still reaches the shell.')), h('div', { class: 'sv' }, pal), h('span', {}))),
        h('div', { class: 'panel' }, h('b', {}, 'SSH detach prefix'), h('p', { class: 'dim', style: 'margin:4px 0 8px' }, 'Over SSH, press the prefix and then q to detach (now: ', h('kbd', {}, prefixes.find((x) => x[0] === p.prefix)[1] + ' q'), '). In the web terminal the prefix always goes to the shell; use the Detach button instead.'), tbl));
    } else if (current === 'sshkeys') renderKeys();
    else if (current === 'account') {
      const u = A.me.user;
      body.append(h('h2', {}, 'Account'), h('div', { class: 'panel' }, h('div', { class: 'kv2' }, h('span', { class: 'dim' }, 'User'), h('span', {}, u.username + (u.display_name && u.display_name !== u.username ? ' (' + u.display_name + ')' : '')),
        h('span', { class: 'dim' }, 'Login type'), h('span', {}, (u.provider_name || u.provider) + (u.provider === 'oidc' ? ' (SSH keys)' : ' (password' + (u.has_password ? '' : ' not set') + ', SSH keys)')),
        h('span', { class: 'dim' }, 'Roles'), h('span', {}, (u.roles || []).join(', ')), h('span', { class: 'dim' }, 'SSH'), h('code', {}, A.me.ssh_hint))),
      h('div', { class: 'panel' }, h('button', { class: 'btn', on: { click: A.signOut } }, A.icon('logout'), ' Sign out'), ' ',
        h('button', { class: 'btn', on: { click: async () => { if (await A.confirm('Sign out everywhere?', ['This ends all your web logins in every browser. Sessions keep running, and SSH connections are not affected.'], 'Sign out everywhere')) { await A.api('POST', '/web/logout', { all: true }).catch(() => {}); location.href = '/login'; } } } }, 'Sign out everywhere')));
    }
  }

  async function renderKeys() {
    body.append(h('h2', {}, 'SSH keys'), h('p', { class: 'lead' }, 'Public keys you use to log in to Airlock over SSH. They are not copied into your sessions. The same list is in the SSH menu under Options › SSH keys.'));
    const panel = h('div', { class: 'panel' }, h('span', { class: 'dim' }, 'Loading…'));
    body.append(panel);
    let k;
    try { k = await A.api('GET', '/keys'); } catch (e) { A.clear(panel).append(h('span', { class: 'err' }, A.errText(e))); return; }
    A.clear(panel);
    let stepErr = null;
    try { stepErr = sessionStorage.getItem('airlock.stepup.error'); sessionStorage.removeItem('airlock.stepup.error'); } catch (e) {}
    if (stepErr) A.alert('Confirm it\'s you', stepErr);
    else if (openNewKey) { openNewKey = false; setTimeout(() => newKey(k), 0); }
    const full = k.keys.length >= k.max;
    panel.append(h('div', { style: 'display:flex;align-items:center;margin-bottom:8px' }, h('b', {}, 'SSH keys (' + k.keys.length + '/' + k.max + ')'), h('span', { style: 'flex:1' }),
      full ? h('span', { class: 'dim', style: 'margin-right:10px' }, 'Key limit reached (' + k.keys.length + '/' + k.max + ')') : null,
      h('button', { class: 'btn primary', disabled: full, on: { click: () => newKey(k) } }, A.icon('plus'), ' New key')));
    if (!k.keys.length) {
      panel.append(h('p', {}, 'No SSH keys yet.'), h('p', { class: 'dim' }, 'Find your public key with ', h('code', {}, 'cat ~/.ssh/id_ed25519.pub'), ' and add it with New key.'));
      return;
    }
    panel.append(h('table', { class: 't' }, h('tr', {}, ['Title', 'Type', 'Fingerprint', 'Added', 'Last used', ''].map((x) => h('th', {}, x))),
      k.keys.map((key) => h('tr', {}, h('td', {}, key.title), h('td', {}, key.label + (key.type.startsWith('ssh-rsa') || key.type.startsWith('ecdsa') ? ' ' + key.bits : '')),
        h('td', { class: 'mono', title: key.fingerprint }, key.fingerprint.slice(0, 20) + '…'), h('td', {}, new Date(key.created_at).toLocaleDateString()),
        h('td', {}, key.last_used_at ? A.date(key.last_used_at) + (key.last_used_ip ? ' from ' + key.last_used_ip : '') : 'never'),
        h('td', { class: 'r' }, h('button', { class: 'btn sm', on: { click: () => deleteKey(key, k) } }, A.icon('trash'), ' Delete'))))));
  }

  async function newKey(k) {
    const ok = await A.reauth();
    if (!ok) return;
    const ta = h('textarea', { rows: 4, style: 'width:100%', placeholder: 'ssh-ed25519 AAAAC3Nza… you@laptop', spellcheck: false });
    const title = h('input', { type: 'text', maxLength: 64, style: 'width:100%' });
    const err = h('div', { class: 'error-line' });
    const titleWrap = h('div', { class: 'hidden' }, h('label', { class: 'field' }, 'Title'), title, h('div', { class: 'dim', style: 'font-size:12px' }, 'Pre-filled from the key comment. Max 64 characters.'));
    let checked = false;
    const check = () => {
      const msg = A.checkKey(ta.value);
      err.textContent = msg;
      if (msg) { checked = false; titleWrap.classList.add('hidden'); return false; }
      if (!checked) { const f = ta.value.trim().split(/\s+/); title.value = f.slice(2).join(' ').slice(0, 64); titleWrap.classList.remove('hidden'); checked = true; title.focus(); }
      return true;
    };
    ta.addEventListener('input', () => { if (ta.value.includes('PRIVATE KEY')) { err.textContent = A.checkKey(ta.value); ta.value = ''; } else { checked = false; titleWrap.classList.add('hidden'); err.textContent = ''; } });
    const add = async (close) => {
      if (!checked) { check(); return true; }
      try { const r = await A.api('POST', '/keys', { key: ta.value.trim(), title: title.value.trim() }); close(); render(); A.toast('keyadded', { kind: 'info', title: 'Key added', text: r.fingerprint }); setTimeout(() => A.dismissToast('keyadded'), 6000); }
      catch (e) { err.textContent = A.errText(e); if (e.code === 'reauth_required') { close(); newKey(k); } }
      return true;
    };
    A.modal({ title: 'New SSH key', body: h('div', {}, h('label', { class: 'field' }, 'Public key (one line)'), ta,
      h('div', { class: 'dim', style: 'font-size:12px' }, 'Allowed: ed25519, ECDSA, RSA (2048+ bits), FIDO security keys (sk-…). Never paste a private key.'), titleWrap, err),
    buttons: [{ label: 'Cancel', link: true }, { label: 'Add key', primary: true, onClick: add }] });
  }

  async function deleteKey(key, k) {
    const lines = [h('div', { class: 'kv2' }, h('span', { class: 'dim' }, 'Title'), h('span', {}, key.title), h('span', { class: 'dim' }, 'Fingerprint'), h('span', { class: 'mono' }, key.fingerprint))];
    if (k.keys.length === 1 && !k.has_password) lines.push(h('p', { class: 'warn', style: 'margin-top:10px' }, '! This is your last way to log in over SSH. To get back in you\'ll need the web login or an admin.'));
    if (!(await A.confirm('Delete this key?', lines, 'Delete', { danger: true, warn: true }))) return;
    try { await A.api('DELETE', '/keys/' + key.id); render(); } catch (e) { A.alert('Can\'t delete the key', A.errText(e)); }
  }

  window.addEventListener('hashchange', () => { current = (location.hash || '#appearance').slice(1); render(); });
  let booted = false;
  A.onMe(() => { if (!booted) { booted = true; render(); } });
  A.boot({ crumb: 'Settings', poll: 15000 }).catch(() => {});
})();
