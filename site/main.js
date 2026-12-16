// Shows the newest release, pre-releases included, next to the download
// button and in the install commands. The page is complete without it: on
// any failure nothing changes.
(function () {
  'use strict';

  var api = 'https://api.github.com/repos/YahorSviarchkou/berth/releases?per_page=1';

  if (!window.fetch) return;

  fetch(api, { headers: { Accept: 'application/vnd.github+json' } })
    .then(function (res) {
      return res.ok ? res.json() : null;
    })
    .then(function (list) {
      var rel = list && list[0];
      if (!rel || typeof rel.tag_name !== 'string') return;

      var tag = rel.tag_name;
      var version = tag.replace(/^v/, '');
      if (!/^\d+\.\d+\.\d+$/.test(version)) return;

      var label = document.getElementById('release');
      var link = document.createElement('a');
      link.href = rel.html_url;
      link.textContent = 'Latest: ' + tag;
      label.textContent = '';
      label.appendChild(link);
      if (rel.prerelease) {
        var badge = document.createElement('span');
        badge.className = 'pre-badge';
        badge.textContent = 'pre-release';
        label.appendChild(badge);
      }
      label.hidden = false;

      var hint = document.getElementById('release-hint');
      hint.textContent = ', newest: ' + tag + (rel.prerelease ? ' (pre-release)' : '');
      hint.hidden = false;

      var slots = document.querySelectorAll('.ver');
      for (var i = 0; i < slots.length; i++) {
        slots[i].textContent = version;
      }
    })
    .catch(function () {});
})();
