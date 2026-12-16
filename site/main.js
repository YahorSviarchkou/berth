// Shows the newest release, pre-releases included, next to the download
// button and in the install commands, and points the download buttons at its
// files. The page is complete without it: on any failure the buttons keep
// pointing at the Releases page.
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

      showDownloads(rel, version);

      var slots = document.querySelectorAll('.ver');
      for (var i = 0; i < slots.length; i++) {
        slots[i].textContent = version;
      }
    })
    .catch(function () {});

  // Only links into this repository's release downloads are used.
  var downloadPrefix = 'https://github.com/YahorSviarchkou/berth/releases/download/';

  function findAsset(rel, pattern) {
    var assets = rel.assets || [];
    for (var i = 0; i < assets.length; i++) {
      var a = assets[i];
      if (pattern.test(a.name) && typeof a.browser_download_url === 'string' &&
          a.browser_download_url.indexOf(downloadPrefix) === 0) {
        return a;
      }
    }
    return null;
  }

  function size(bytes) {
    return (bytes / 1048576).toFixed(1) + ' MB';
  }

  function point(id, fileId, asset) {
    if (!asset) return;
    document.getElementById(id).href = asset.browser_download_url;
    document.getElementById(fileId).textContent = asset.name + ' · ' + size(asset.size);
  }

  function showDownloads(rel, version) {
    var v = version.replace(/\./g, '\\.');
    point('dl-tar', 'dl-tar-file', findAsset(rel, new RegExp('^berth-' + v + '-linux-amd64\\.tar\\.gz$')));
    point('dl-deb', 'dl-deb-file', findAsset(rel, new RegExp('^berth_' + v + '_amd64\\.deb$')));

    var sums = findAsset(rel, /^SHA256SUMS$/);
    if (sums) {
      var sumsLink = document.getElementById('dl-sums');
      sumsLink.href = sums.browser_download_url;
      sumsLink.hidden = false;
    }

    var meta = document.getElementById('dl-meta');
    meta.textContent = 'Version ' + version + (rel.prerelease ? ' (pre-release)' : '');
    if (rel.published_at) {
      var date = new Date(rel.published_at);
      if (!isNaN(date)) {
        meta.textContent += ', published ' + date.toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' });
      }
    }
    meta.textContent += '. ';
    var notes = document.createElement('a');
    notes.href = rel.html_url;
    notes.textContent = 'Release notes';
    meta.appendChild(notes);
    meta.appendChild(document.createTextNode(' · '));
    var all = document.createElement('a');
    all.href = 'https://github.com/YahorSviarchkou/berth/releases';
    all.textContent = 'All releases';
    meta.appendChild(all);
    meta.hidden = false;
  }
})();
