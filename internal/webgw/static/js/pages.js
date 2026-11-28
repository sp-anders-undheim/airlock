/* Image catalogue (UX §4) and Help & SSH access pages. */
'use strict';
(function () {
  const A = window.Airlock, h = A.h;
  const page = document.body.dataset.page;
  const nav = A.$('#pnav'), body = A.$('#pbody');
  A.newSession = () => (location.href = '/workspace?new=1');

  function navLinks(active) {
    A.clear(nav).append(h('div', { class: 'pt' }, 'Airlock'),
      h('a', { href: '/' }, A.icon('home'), 'Home'), h('a', { href: '/workspace' }, A.icon('terminal'), 'Workspace'),
      h('a', { href: '/catalogue', class: active === 'catalogue' ? 'active' : '' }, A.icon('box'), 'Image catalogue'),
      h('a', { href: '/help', class: active === 'help' ? 'active' : '' }, A.icon('help'), 'Help & SSH access'),
      h('a', { href: '/settings' }, A.icon('gear'), 'All settings…'));
  }

  async function catalogue() {
    navLinks('catalogue');
    let cat;
    try { cat = await A.api('GET', '/catalogue'); } catch (e) { body.append(h('p', { class: 'err' }, A.errText(e))); return; }
    const draw = () => {
      A.clear(body).append(h('h2', {}, 'Image catalogue'), h('p', { class: 'lead' }, 'Approved images and tags. latest is the default; older tags can be pinned. Favourites (★) are listed first in the new-session picker, on the web and over SSH. Deprecated tags show their end-of-life date and can\'t be used for new sessions after it.'));
      for (const c of cat) {
        body.append(h('div', { class: 'panel' },
          h('div', { style: 'display:flex;align-items:center;gap:10px' }, h('button', { class: 'star' + (c.favourite ? ' on' : ''), style: 'font-size:18px', title: c.favourite ? 'Remove from favourites' : 'Add to favourites',
            on: { click: async () => { await A.api(c.favourite ? 'DELETE' : 'PUT', '/favourites/' + encodeURIComponent(c.name)); c.favourite = !c.favourite; cat.sort((a, b) => b.favourite - a.favourite); draw(); A.loadMe(); } } }, '★'),
          h('b', { class: 'mono', style: 'font-size:16px' }, c.name), h('span', { class: 'dim mono' }, c.repository)),
          h('p', { style: 'margin:6px 0' }, c.description), c.tools && c.tools.length ? h('div', { class: 'chips' }, c.tools.map((t) => h('span', {}, t))) : null,
          h('table', { class: 't' }, h('tr', {}, ['Tag', 'Version', 'Published', 'Status', ''].map((x) => h('th', {}, x))),
            c.tags.map((t) => h('tr', {}, h('td', { class: 'mono' }, t.tag), h('td', {}, t.version || '-'), h('td', {}, t.published_at ? A.ago(t.published_at) + ' ago' : '-'),
              h('td', {}, t.end_of_life ? h('span', { class: 'badge err' }, 'end of life ' + t.eol) : t.deprecated ? h('span', { class: 'badge warn' }, 'deprecated' + (t.eol ? ', EOL ' + t.eol : '')) : h('span', { class: 'badge' }, t.tag === 'latest' ? 'default' : 'available')),
              h('td', { class: 'r' }, t.end_of_life ? null : h('button', { class: 'btn sm', on: { click: () => start(c, t) } }, 'Start')))))));
      }
      if (!cat.length) body.append(h('p', { class: 'dim' }, 'No images are approved for you yet.'));
    };
    const start = async (c, t) => {
      try { const s = await A.api('POST', '/sessions', { image: c.name, tag: t.tag, name: '' }); location.href = '/workspace?open=' + s.number; }
      catch (e) { A.alert('Can\'t start a new session', A.errText(e)); }
    };
    draw();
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
  A.onMe(() => { if (booted) return; booted = true; if (page === 'catalogue') catalogue(); else help(); });
  A.boot({ crumb: page === 'catalogue' ? 'Image catalogue' : 'Help', poll: 15000 }).catch(() => {});
})();
