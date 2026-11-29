/* Home screen (UX §3.2): the web twin of the SSH intro screen. */
'use strict';
(function () {
  const A = window.Airlock, h = A.h;
  A.inlineQuota = true;    // home uses an inline banner, not a toast
  A.inlineNotices = true;  // ended-session notices are inline cards here
  const root = A.$('#home');
  const open = (n) => (location.href = '/workspace?open=' + n);
  A.openSession = (n) => {
    const s = A.me.sessions.find((x) => x.number === n);
    if (s && s.state === 'ended') A.relaunch(s, false).then((r) => r && open(n));
    else open(n);
  };
  A.newSession = () => (location.href = '/workspace?new=1');

  function render(me) {
    A.clear(root);
    const active = me.sessions.filter((s) => s.state !== 'ended');
    const atLimit = me.limits.active >= me.limits.max_sessions;
    root.append(h('h1', {}, (active.length ? 'Welcome back, ' : 'Welcome, ') + me.user.username),
      h('div', { class: 'sub' }, me.sessions.length ? me.limits.active + ' of ' + me.limits.max_sessions + ' sessions · home ' + A.gib(me.home.used_bytes) + ' / ' + A.quota(me.home.quota_bytes)
        : 'A session is a disposable container from an approved image. Your home (~) is the only thing that persists, and it is mounted in every session.'));

    // ended-session notices (UX §1.2)
    for (const s of me.sessions.filter((x) => x.notice)) {
      const seen = () => A.api('POST', '/sessions/' + s.number + '/seen').then(A.loadMe);
      root.append(h('div', { class: 'banner warnb' }, h('b', {}, '! ' + A.label(s) + ' ended'),
        h('div', {}, 'Reason: ' + s.ended_text + (s.ended_at ? ' at ' + A.time(s.ended_at) : '') + '. Everything outside your home directory was reset.'),
        h('div', { class: 'actions' }, h('button', { class: 'btn primary sm', on: { click: () => { seen(); A.relaunch(s, false).then((r) => r && open(s.number)); } } }, 'Recreate'),
          h('button', { class: 'btn sm', on: { click: () => A.api('POST', '/sessions/' + s.number + '/remove').then(A.loadMe) } }, 'Remove'),
          h('button', { class: 'btn link sm', on: { click: seen } }, 'Later'))));
    }
    if (me.home.warn) {
      root.append(h('div', { class: 'banner' }, h('b', {}, (me.home.full ? 'Your home is full' : 'Your home is ' + me.home.percent.toFixed(0) + '% full') + ' · ' + A.gib(me.home.used_bytes) + ' / ' + A.quota(me.home.quota_bytes)),
        h('div', {}, me.home.full ? 'New sessions are blocked until you free up space in ~. Delete files from a running session, or ask an admin for more space.'
          : 'When it is full, programs can fail to write to ~ and new sessions are blocked. Delete big files, or ask an admin for more space.'),
        h('div', { class: 'actions' }, h('button', { class: 'btn sm', on: { click: A.storageModal } }, 'Manage storage…'))));
    }
    const last = me.sessions.find((s) => s.number === me.last_used && s.state !== 'ended');
    if (last) {
      let sub = [last.state + (last.started_at ? ' ' + A.ago(last.started_at) : ''), last.attached ? 'attached (' + (last.attach_channel || '?') + ')' : 'detached'];
      if (last.last_used_at) sub.push('last used ' + A.since(last.last_used_at) + (last.attach_channel ? ' (' + last.attach_channel + ')' : ''));
      if (last.newer_digest) sub.push('newer image available');
      let warn = false;
      if (last.idle_ends_at && !last.attached) {
        const left = A.until(last.idle_ends_at);
        if (left < Math.min(1800, me.policy.idle_timeout_sec * 0.8)) {
          sub = ['! stops in ' + A.dur(Math.max(60, left)) + ': no terminal attached for ' + A.ago(last.detached_at || last.started_at) + ' (' + me.policy.text + ')'];
          warn = true;
        }
      }
      root.append(h('button', { class: 'card primary', on: { click: () => open(last.number) } }, h('span', { class: 'ci' }, A.icon('terminal')),
        h('span', { class: 'cb' }, h('div', { class: 'ct' }, 'Resume #' + last.number + ' ', h('span', { class: 'mono' }, last.ref), last.name ? h('span', { class: 'dim', style: 'font-weight:400' }, ' (' + last.name + ')') : null),
          h('div', { class: 'cs' + (warn ? ' warn' : '') }, sub.join(' · '))), h('kbd', {}, 'R')));
    }
    const favs = me.prefs.favourites || [];
    const disabled = atLimit || me.home.full;
    root.append(h('button', { class: 'card' + (disabled ? ' disabled' : ''), disabled, title: atLimit ? 'Session limit reached' : null, on: { click: () => !disabled && A.newSession() } },
      h('span', { class: 'ci' }, A.icon('plus')),
      h('span', { class: 'cb' }, h('div', { class: 'ct' }, 'New session…'),
        h('div', { class: 'cs' }, atLimit ? 'Session limit reached (' + me.limits.active + '/' + me.limits.max_sessions + '). Stop or remove a session first.'
          : me.home.full ? 'Your home is full: free up space first.' : ['Pick an image and tag', ...favs.map((f) => '★ ' + f + ':latest')].join(' · '))), h('kbd', {}, 'N')));

    if (me.sessions.length) {
      const list = h('div', { class: 'list' }, h('div', { class: 'lh' }, 'Your sessions (' + me.limits.active + '/' + me.limits.max_sessions + ')'));
      for (const s of me.sessions) {
        let st, go;
        if (s.state === 'running') {
          st = 'running ' + A.ago(s.started_at) + (s.attached ? ' · attached (' + s.attach_channel + ')' : ' · detached');
          go = h('button', { class: 'go', on: { click: () => open(s.number) } }, 'Open ▸');
        } else if (s.state === 'starting') {
          st = 'starting…';
          go = h('button', { class: 'go', on: { click: () => open(s.number) } }, 'Open ▸');
        } else {
          st = 'ended · ' + (s.ended_text || s.ended_reason);
          go = h('span', {}, h('button', { class: 'go', on: { click: () => A.relaunch(s, false).then((r) => r && open(s.number)) } }, 'Recreate ▸'), ' ',
            h('button', { class: 'go dim', on: { click: () => A.confirmRemove(s) } }, 'Remove'));
        }
        list.append(h('div', { class: 'srow' }, h('span', { class: 'dot ' + (s.state === 'running' ? '' : s.state) }), h('span', { class: 'num' }, '#' + s.number),
          h('span', { class: 'img mono' }, s.ref), h('span', { class: 'nm' }, s.name || ''),
          s.newer_digest ? h('span', { class: 'badge' }, 'newer image') : null,
          s.tag_deprecated ? h('span', { class: 'badge warn', title: 'Restart offers ' + (s.newest_tag || 'a newer tag') }, '! deprecated' + (s.tag_eol ? ' · EOL ' + s.tag_eol : '')) : null, h('span', { class: 'st' }, st), go));
      }
      root.append(list);
    }
    root.append(h('div', { class: 'homebar' + (me.home.warn ? ' full' : '') }, A.icon('home'), h('span', {}, 'Home'),
      h('span', { class: 'bar' }, h('i', { style: 'width:' + Math.min(100, me.home.percent) + '%' })),
      h('span', { class: 'dim' }, A.gib(me.home.used_bytes) + ' / ' + A.quota(me.home.quota_bytes))));
    root.append(h('div', { class: 'hint' }, 'Same sessions over SSH: ', h('code', {}, me.ssh_hint), ' · ', h('kbd', {}, A.paletteKeyLabel()), ' commands'));
  }

  A.letterKeys = {
    r: () => { const s = A.me.sessions.find((x) => x.number === A.me.last_used && x.state !== 'ended'); if (s) open(s.number); },
    n: () => { if (A.me.limits.active < A.me.limits.max_sessions) A.newSession(); },
  };
  A.paletteItems = () => [];
  A.onMe(render);
  A.boot({ crumb: 'Home' }).catch(() => {});
})();
