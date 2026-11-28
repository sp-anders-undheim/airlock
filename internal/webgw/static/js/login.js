'use strict';
(function () {
  try { document.documentElement.dataset.theme = localStorage.getItem('airlock.theme') || 'default'; } catch (e) {}
  const q = new URLSearchParams(location.search);
  if (q.get('error')) document.getElementById('err').textContent = q.get('error');
  if (q.get('user')) { document.getElementById('username').value = q.get('user'); document.getElementById('password').focus(); }
})();
