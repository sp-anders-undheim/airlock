/* End of an OIDC redirect (sign-in or step-up). Same-origin page, so the next navigation carries the
   SameSite=Strict session cookie. A step-up popup tells its opener and closes itself. */
'use strict';
(function () {
  const d = document.body.dataset;
  const ok = d.ok === 'true';
  if (d.mode === 'stepup') {
    try {
      if (window.opener && !window.opener.closed) {
        window.opener.postMessage({ type: 'airlock-stepup', ok, error: d.msg || '' }, location.origin);
        window.close();
      }
    } catch (e) { /* opener gone or cross-origin: fall through to the full-page path */ }
    if (!ok) { try { sessionStorage.setItem('airlock.stepup.error', d.msg || 'Sign-in failed.'); } catch (e) {} }
  }
  location.replace(d.next || '/');
})();
