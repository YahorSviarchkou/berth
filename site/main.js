// Turns the install methods into tabs, adds Copy to the commands, and shows
// the newest release, pre-releases included but not test builds such as
// 0.3.0-dev, in the hero and the install commands, pointing the download buttons at its files. The page is complete
// without it: the methods stay stacked and the buttons keep pointing at the
// Releases page.
(function () {
  'use strict';

  setUpTabs();
  setUpCopy();
  showRelease();

  // Install method tabs. The selected tab follows the URL hash
  // (#install-deb, #install-tarball, #install-source) so a method can be
  // linked; nothing is stored.
  function setUpTabs() {
    var methods = document.getElementById('methods');
    var list = methods && methods.querySelector('[role="tablist"]');
    if (!list) return;
    var tabs = Array.prototype.slice.call(list.querySelectorAll('[role="tab"]'));

    tabs.forEach(function (tab) {
      var panel = document.getElementById(tab.getAttribute('aria-controls'));
      panel.setAttribute('role', 'tabpanel');
      panel.setAttribute('aria-labelledby', tab.id);
      tab.addEventListener('click', function () {
        select(tab, true);
      });
    });

    list.addEventListener('keydown', function (e) {
      var i = tabs.indexOf(document.activeElement);
      if (i < 0) return;
      var next;
      if (e.key === 'ArrowRight') next = tabs[(i + 1) % tabs.length];
      else if (e.key === 'ArrowLeft') next = tabs[(i - 1 + tabs.length) % tabs.length];
      else if (e.key === 'Home') next = tabs[0];
      else if (e.key === 'End') next = tabs[tabs.length - 1];
      else return;
      e.preventDefault();
      select(next, true);
      next.focus();
    });

    function select(tab, fromUser) {
      tabs.forEach(function (t) {
        var on = t === tab;
        t.setAttribute('aria-selected', on ? 'true' : 'false');
        t.tabIndex = on ? 0 : -1;
        document.getElementById(t.getAttribute('aria-controls')).hidden = !on;
      });
      if (fromUser && window.history && history.replaceState) {
        history.replaceState(null, '', '#' + tab.getAttribute('aria-controls'));
      }
    }

    function tabForHash() {
      var id = window.location.hash.slice(1);
      for (var i = 0; i < tabs.length; i++) {
        if (tabs[i].getAttribute('aria-controls') === id) return tabs[i];
      }
      return null;
    }

    // A link to a method selects it and scrolls to the tabs, not past them.
    function followHash(e) {
      var tab = tabForHash();
      if (!tab) return;
      select(tab, false);
      // A followed link scrolls smoothly; a page opened at a method jumps.
      list.scrollIntoView({ block: 'start', behavior: e && e.type === 'hashchange' ? 'auto' : 'instant' });
    }

    methods.classList.add('tabbed');
    list.hidden = false;
    select(tabForHash() || tabs[0], false);
    window.addEventListener('hashchange', followHash);
    if (tabForHash()) {
      followHash();
      // The browser scrolls to the fragment again once the page has loaded.
      window.addEventListener('load', followHash);
    }
  }

  // Copy buttons next to the commands, only where the Clipboard API exists.
  function setUpCopy() {
    if (!navigator.clipboard || !navigator.clipboard.writeText) return;
    var buttons = document.querySelectorAll('.copy');
    Array.prototype.forEach.call(buttons, function (button) {
      var code = button.parentNode.querySelector('code');
      var timer = 0;
      button.hidden = false;
      button.parentNode.classList.add('has-copy');
      button.addEventListener('click', function () {
        navigator.clipboard.writeText(code.textContent).then(function () {
          button.textContent = 'Copied';
          button.classList.add('done');
          clearTimeout(timer);
          timer = setTimeout(function () {
            button.textContent = 'Copy';
            button.classList.remove('done');
          }, 1500);
        }, function () {});
      });
    });
  }

  // Only links into this repository's release downloads are used.
  var downloadPrefix = 'https://github.com/YahorSviarchkou/berth/releases/download/';

  function showRelease() {
    if (!window.fetch) return;
    var api = 'https://api.github.com/repos/YahorSviarchkou/berth/releases?per_page=10';

    fetch(api, { headers: { Accept: 'application/vnd.github+json' } })
      .then(function (res) {
        return res.ok ? res.json() : null;
      })
      .then(function (list) {
        // Newest first; a tag with a suffix is a test build.
        var rel = (list || []).filter(function (r) {
          return /^v?\d+\.\d+\.\d+$/.test(r.tag_name);
        })[0];
        if (!rel) return;

        var tag = rel.tag_name;
        var version = tag.replace(/^v/, '');

        var label = document.getElementById('release');
        var link = document.createElement('a');
        link.href = rel.html_url;
        link.textContent = tag;
        label.textContent = '';
        label.appendChild(link);
        if (rel.prerelease) {
          label.appendChild(document.createTextNode(' · '));
          var pre = document.createElement('span');
          pre.className = 'pre';
          pre.textContent = 'pre-release';
          label.appendChild(pre);
        }
        label.hidden = false;

        showDownloads(rel, version);

        var slots = document.querySelectorAll('.ver');
        for (var i = 0; i < slots.length; i++) {
          slots[i].textContent = version;
        }
      })
      .catch(function () {});
  }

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
    var deb = findAsset(rel, new RegExp('^berth_' + v + '_amd64\\.deb$'));
    point('dl-deb', 'dl-deb-file', deb);
    point('dl-tar', 'dl-tar-file', findAsset(rel, new RegExp('^berth-' + v + '-linux-amd64\\.tar\\.gz$')));
    if (deb) {
      document.getElementById('hero-deb').href = deb.browser_download_url;
    }

    var win = findAsset(rel, new RegExp('^berth-' + v + '-windows-amd64-developer\\.zip$'));
    if (win) {
      document.getElementById('dl-win').href = win.browser_download_url;
    }

    var sums = findAsset(rel, /^SHA256SUMS$/);
    if (sums) {
      document.getElementById('dl-sums').href = sums.browser_download_url;
    }

    var meta = document.getElementById('dl-meta');
    meta.textContent = 'Newest: version ' + version + (rel.prerelease ? ' (pre-release)' : '');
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
