// sentient web UI: theme toggle and clickable prompt rows (from the mockup).
(function () {
  var root = document.documentElement;
  var btn = document.getElementById('theme');
  if (btn) {
    btn.addEventListener('click', function () {
      var cur = root.getAttribute('data-theme');
      if (!cur) cur = window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark';
      var next = cur === 'light' ? 'dark' : 'light';
      root.setAttribute('data-theme', next);
      try { localStorage.setItem('sentient-theme', next); } catch (e) {}
    });
  }

  // prompt page: every section but Needs attention (the reply, the files, the
  // network, the trace) starts folded and opens and closes from its header row;
  // a tile linking to #<name> opens the drawer
  ['reply', 'trace', 'files', 'network'].forEach(function (name) {
    var btn = document.getElementById(name + '-toggle');
    var body = document.getElementById(name + '-body');
    var card = document.getElementById(name);
    if (!btn || !body) return;
    var set = function (open) {
      body.hidden = !open;
      if (card) card.classList.toggle('collapsed', !open);
      btn.setAttribute('aria-expanded', open ? 'true' : 'false');
      var lbl = btn.querySelector('.lbl-txt');
      if (lbl) lbl.textContent = open ? btn.dataset.hide : btn.dataset.show;
    };
    btn.addEventListener('click', function () { set(body.hidden); });
    // a section whose title is the toggle opens from anywhere on its header
    var head = btn.closest('.card-head');
    if (head && btn.classList.contains('head-toggle')) {
      head.addEventListener('click', function (e) {
        if (e.target.closest('a') || btn.contains(e.target)) return;
        set(body.hidden);
      });
    }
    document.querySelectorAll('a[href="#' + name + '"]').forEach(function (a) {
      a.addEventListener('click', function () { set(true); });
    });
  });

  // filter selects apply as soon as they change
  document.querySelectorAll('select[data-autosubmit]').forEach(function (sel) {
    sel.addEventListener('change', function () { sel.form.submit(); });
  });

  // whole prompt row is clickable
  document.querySelectorAll('.prompts tbody tr[data-href]').forEach(function (tr) {
    tr.addEventListener('click', function (e) {
      if (e.target.closest('a')) return;
      location.href = tr.getAttribute('data-href');
    });
  });
})();
