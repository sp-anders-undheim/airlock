/* Request-access page (UX §3.1, auth APPROVED round 02): shown after a successful external sign-in when no Airlock
   account exists. It can only show and submit the person's own request, and sign out. Minimal text. */
'use strict';
(function () {
  const A = window.Airlock, h = A.h;
  try { document.documentElement.dataset.theme = localStorage.getItem('airlock.theme') || 'default'; } catch (e) {}
  const root = A.$('#root');
  const day = (t) => new Date(t).toLocaleDateString('en-GB', { day: 'numeric', month: 'short' }) + '.';

  async function call(method, body) {
    const opts = { method, headers: { 'X-Airlock-CSRF': '1' }, credentials: 'same-origin' };
    if (body) { opts.headers['Content-Type'] = 'application/json'; opts.body = JSON.stringify(body); }
    let resp;
    try { resp = await fetch(method === 'GET' ? '/request/state' : '/request/submit', opts); } catch (e) { throw { error: 'Airlock is not reachable. Try again in a moment.' }; }
    if (resp.status === 401) { location.href = '/login'; throw { error: 'signed out' }; }
    const data = await resp.json().catch(() => ({}));
    if (!resp.ok) throw data;
    return data;
  }

  const signOut = () => { const f = h('form', { method: 'POST', action: '/logout' }); document.body.appendChild(f); f.submit(); };
  const signOutBtn = (primary) => h('button', { class: 'btn' + (primary ? ' primary' : ''), type: 'button', on: { click: signOut } }, 'Sign out');

  function card(wide, ...kids) {
    A.clear(root).append(h('div', { class: 'acard' + (wide ? ' wide' : '') },
      h('h1', {}, A.icon('logo'), 'Airlock'), h('div', { class: 'sub' }, 'Access request'), kids));
  }
  const head = (icon, cls, title, line) => h('div', { class: 'rhead' }, A.icon(icon, cls), h('div', {}, h('b', {}, title), line ? h('span', {}, line) : null));
  const msg = (text, warn) => h('div', { class: 'msg' + (warn ? ' warn' : '') }, A.icon(warn ? 'alert' : 'x'), h('span', {}, text));

  function form(st, note) {
    const reason = h('textarea', { maxlength: 500, placeholder: 'e.g. Oracle migration, ticket CHG-4821' });
    reason.value = note || '';
    const err = h('div');
    const send = h('button', { class: 'btn primary', type: 'submit' }, 'Request access');
    const f = h('form', { on: { submit: async (e) => {
      e.preventDefault();
      send.disabled = true;
      A.clear(err);
      try { render(await call('POST', { reason: reason.value }), true); } catch (x) { err.append(msg(A.errText(x))); send.disabled = false; }
    } } },
    head('hand', 'hi', 'You don\'t have access to Airlock yet'),
    st.state === 'expired' ? h('div', { class: 'msg warn', style: 'margin:0 0 12px' }, A.icon('alert'), h('span', {}, 'Your previous request expired.')) : null,
    h('div', { class: 'idbox' }, h('span', { class: 'k' }, 'Username'), h('span', { class: 'mono' }, st.username),
      h('span', { class: 'k' }, 'Name'), h('span', {}, st.display_name || '—'), h('span', { class: 'k' }, 'Email'), h('span', {}, st.email || '—')),
    h('label', { class: 'field' }, 'Reason (optional)'), reason, err,
    h('div', { class: 'actions' }, signOutBtn(false), send));
    card(true, f);
    reason.focus();
  }

  function render(st, justSent) {
    switch (st.state) {
      case 'pending':
        if (justSent) card(false, head('checkc', 'ok', 'Request sent', 'You can sign in once an admin approves it.'), h('div', { class: 'actions' }, signOutBtn(false)));
        else card(false, head('hourglass', 'wait', 'Waiting for an admin', 'Requested ' + day(st.requested_at)), h('div', { class: 'actions' }, signOutBtn(false)));
        break;
      case 'rejected':
        card(false, head('ban', 'no', 'Your request was rejected', 'You can request again from ' + day(st.retry_from)),
          st.note ? h('div', { class: 'quote' }, '"' + st.note + '"') : null, h('div', { class: 'actions' }, signOutBtn(false)));
        break;
      case 'approved':
        // Not mocked up: the admin approved while this page was open. A normal sign-in is needed now.
        card(false, head('checkc', 'ok', 'You have access', 'Sign in again to start.'), h('div', { class: 'actions' },
          h('button', { class: 'btn primary', type: 'button', on: { click: signOut } }, 'Sign in')));
        break;
      case 'expired':
        form(st, st.previous_reason);
        break;
      case 'closed':
        // Access requests are switched off (auth.access_requests): nothing to submit.
        card(false, head('ban', 'no', 'You don\'t have access to Airlock', 'Ask an administrator.'), h('div', { class: 'actions' }, signOutBtn(false)));
        break;
      default:
        form(st, '');
    }
  }

  call('GET').then((st) => render(st, false), (e) => card(false, msg(A.errText(e)), h('div', { class: 'actions' }, signOutBtn(false))));
})();
