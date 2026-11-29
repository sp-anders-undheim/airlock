/* Help & SSH access page. (The image catalogue is catalogue.js.) */
'use strict';
(function () {
  const A = window.Airlock, h = A.h;
  const nav = A.$('#pnav'), body = A.$('#pbody');
  A.newSession = () => (location.href = '/workspace?new=1');

  function navLinks(active) {
    A.clear(nav).append(h('div', { class: 'pt' }, 'Airlock'),
      h('a', { href: '/' }, A.icon('home'), 'Home'), h('a', { href: '/workspace' }, A.icon('terminal'), 'Workspace'),
      h('a', { href: '/catalogue', class: active === 'catalogue' ? 'active' : '' }, A.icon('box'), 'Image catalogue'),
      h('a', { href: '/help', class: active === 'help' ? 'active' : '' }, A.icon('help'), 'Help & SSH access'),
      h('a', { href: '/settings' }, A.icon('gear'), 'All settings…'));
  }

  function help() {
    navLinks('help');
    const me = A.me;
    const pk = (me.prefs.prefix || 'C-g').replace('C-', 'Ctrl-');
    const hint = me.ssh_hint;
    const cmd = (c, d) => h('tr', {}, h('td', {}, h('code', {}, c)), h('td', {}, d));
    A.clear(body).append(h('h2', {}, 'Help & SSH access'),
      h('p', { class: 'lead' }, 'Airlock gives you a personal, disposable container from an approved image, with your persistent home directory mounted at ~. The web and SSH are two views of the same sessions.'),
      h('div', { class: 'panel' }, h('h3', { style: 'margin-top:0' }, 'Connect over SSH'), h('p', {}, h('code', {}, hint)),
        h('p', { class: 'dim' }, 'Log in with your password or an SSH key you added under All settings… › SSH keys. You land on the Airlock menu, never on the host.'),
        h('table', { class: 't' }, cmd(hint.replace('ssh ', 'ssh -t ') + ' resume', 'attach to the session you used last'), cmd(hint.replace('ssh ', 'ssh -t ') + ' resume 2', 'attach to #2'),
          cmd(hint.replace('ssh ', 'ssh -t ') + ' new base', 'new session from base:latest'), cmd(hint.replace('ssh ', 'ssh -t ') + ' new base:1.0', 'new session with a pinned tag'),
          cmd(hint + ' ls', 'list sessions (add --json for one JSON object per line)'))),
      h('div', { class: 'panel' }, h('h3', { style: 'margin-top:0' }, 'Inside a session'),
        h('table', { class: 't' }, cmd(pk + ' q', 'detach over SSH; the session keeps running'), cmd(pk + ' l', 'detach and list your sessions'), cmd(pk + ' ?', 'help'), cmd(pk + ' ' + pk, 'send ' + pk + ' to the program'),
          cmd('exit', 'ends the attachment; the idle policy decides when the session stops')),
        h('p', { class: 'dim' }, 'In the browser, ' + pk + ' always goes to the shell: use the Detach button or close the tab. The prefix can be changed in All settings… › Keys.')),
      h('div', { class: 'panel' }, h('h3', { style: 'margin-top:0' }, 'What persists'),
        h('p', {}, 'Only your home directory (', h('code', {}, '/home/' + me.user.username), ', ' + A.quota(me.home.quota_bytes) + ') survives. /tmp, installed packages and running processes are lost when a session ends.'),
        h('p', {}, 'Sessions end when you stop them, when the idle policy ends them (', h('b', {}, me.policy.text), '), when an admin stops them or after an outage. Ended sessions stay in your list for ' + A.dur(me.policy.retention_sec) + ' so you can recreate them.')),
      h('div', { class: 'panel' }, h('h3', { style: 'margin-top:0' }, 'Limits'), h('div', { class: 'kv2' }, h('span', { class: 'dim' }, 'Sessions'), h('span', {}, me.limits.active + ' of ' + me.limits.max_sessions),
        h('span', { class: 'dim' }, 'Per session'), h('span', {}, me.limits.cpus + ' CPU · ' + A.quota(me.limits.memory_mib * 1048576) + ' RAM'),
        h('span', { class: 'dim' }, 'Home'), h('span', {}, A.gib(me.home.used_bytes) + ' of ' + A.quota(me.home.quota_bytes)),
        h('span', { class: 'dim' }, 'SSH keys'), h('span', {}, 'up to ' + me.limits.max_keys))),
      h('div', { class: 'panel' }, h('h3', { style: 'margin-top:0' }, 'Try onward SSH'), h('p', {}, 'This PoC has a pretend target server. From a session run ', h('code', {}, 'ssh demo@demo-target'), ' (password ', h('code', {}, 'demo'), ').')));
  }

  let booted = false;
  A.onMe(() => { if (booted) return; booted = true; help(); });
  A.boot({ crumb: 'Help', poll: 15000 }).catch(() => {});
})();
