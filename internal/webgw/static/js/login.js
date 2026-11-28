'use strict';
(function () {
  try { document.documentElement.dataset.theme = localStorage.getItem('airlock.theme') || 'default'; } catch (e) {}
  const q = new URLSearchParams(location.search);
  const box = document.getElementById('err');
  if (q.get('error')) {
    box.querySelector('span').textContent = q.get('error');
    box.classList.remove('hidden');
    if (q.get('level') === 'warn') {
      box.classList.add('warn');
      // amber "can't reach" state: an alert triangle instead of the cross
      box.querySelector('svg').innerHTML = '<path d="M12 3.5 2.8 19.5h18.4z"/><path d="M12 9.5v4.5"/><circle cx="12" cy="16.8" r=".6"/>';
    }
  }
  if (q.get('user')) { document.getElementById('username').value = q.get('user'); document.getElementById('password').focus(); }
})();
