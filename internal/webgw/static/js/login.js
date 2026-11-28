'use strict';
// Login page (UX §3.1, auth APPROVED round 02). LDAP mode or local accounts only: one form. OIDC mode: "Sign in with
// <IdP>" plus the local form folded under "Local account".
(function () {
  try { document.documentElement.dataset.theme = localStorage.getItem('airlock.theme') || 'default'; } catch (e) {}
  const $ = (id) => document.getElementById(id);
  const q = new URLSearchParams(location.search);
  const warnIcon = '<path d="M12 3.5 2.8 19.5h18.4z"/><path d="M12 9.5v4.5"/><circle cx="12" cy="16.8" r=".6"/>';
  function show(box, text, warn) {
    box.querySelector('span').textContent = text;
    box.classList.remove('hidden');
    if (warn) { box.classList.add('warn'); box.querySelector('svg').innerHTML = warnIcon; }
  }
  function layout(info) {
    const oidc = info && info.external === 'oidc';
    if (oidc) {
      $('sso').classList.remove('hidden');
      $('ssoBtn').textContent = 'Sign in with ' + (info.display_name || 'SSO');
      $('localBox').appendChild($('fields'));
      $('localBtn').classList.remove('primary');
      $('username').removeAttribute('autofocus');
    }
    if (q.get('error')) {
      const local = !oidc || q.get('src') !== 'sso';
      if (oidc && local) $('localBox').open = true;
      show(local ? $('err') : $('ssoErr'), q.get('error'), q.get('level') === 'warn');
    }
    if (q.get('user')) { $('username').value = q.get('user'); if (oidc) $('localBox').open = true; $('password').focus(); }
    else if (!oidc) $('username').focus();
    $('loginRoot').style.visibility = '';
  }
  fetch('/login/info', { credentials: 'same-origin' }).then((r) => (r.ok ? r.json() : null)).catch(() => null).then(layout);
})();
