// The winter look of the header, after the one of the app (snowscene.ts): a
// hat on the logo, a tree with lights, a sleigh, and snow along the lower
// edge. Snow falls once when the page opens and after a click on the hat; a
// click on the tree shakes it. To take it out, delete this file and
// winter.css with the lines marked "winter look" in index.html.
//
// It draws from a timer that exists only while something moves, and every
// motion ends by itself. With reduced motion it is one still picture.
(function () {
  'use strict';

  var header = document.querySelector('.top');
  var brand = header && header.querySelector('.brand');
  var nav = header && header.querySelector('nav ul');
  if (!brand || !nav || !window.ResizeObserver || !window.Path2D) return;

  var frameMs = 33;
  // The snow is a height map in columns of this many px.
  var cell = 2;
  var firstShower = 5;
  var hatShower = 3;
  var shakeTime = 1.1;
  var lightsTime = 3;

  // The tree and the sleigh, their feet in the middle at 0, 0.
  var crown = new Path2D('M0-34 6.2-24.5H3.6L9.2-15.5H5.8L12-5H-12L-5.8-15.5H-9.2L-3.6-24.5H-6.2Z');
  var branches = [
    [0, -31.2, 2.6], [-3.6, -25.4, 3], [4.4, -25.4, 2.2], [-6, -16.6, 3.4],
    [5.4, -16.6, 4], [-7.4, -6.2, 4.6], [7, -6.2, 4.2]
  ];
  var bulbs = [
    [0.6, -26.4, '#ffd76a'], [-2.6, -19.6, '#ff8f8f'], [3, -17.4, '#8ab4ff'],
    [-4.8, -10.4, '#ffd76a'], [0.8, -11.6, '#ff8f8f'], [6, -9, '#ffd76a']
  ];
  var sleighBody = new Path2D('M-13.5-15.5C-14-9-12.5-5-8-5H7C11.5-5 14-8 14-12C14-14 11.6-14 11.2-12.4C10.6-10.2 8.6-9.6 6-9.6H-4C-7.4-9.6-8.8-12-9.2-15.6C-9.5-18-13.3-18-13.5-15.5Z');
  var sleighRunners = new Path2D('M-14-.8H11C15.5-.8 17-4 15.4-7M-7.5-5V-.8M5.5-5V-.8');
  var sack = new Path2D('M-6.5-9C-8.5-14-6-17-3.2-18L-4.2-20.6H.8L0-18C3-17 4.6-13 3.2-9Z');

  var canvas = document.createElement('canvas');
  canvas.className = 'winter-snow';
  var ctx = canvas.getContext('2d');
  if (!ctx) return;

  var treeSpot = document.createElement('div');
  treeSpot.className = 'winter-tree';

  // On a 24 grid, the ring of the anchor at 12, 2.
  var box = document.createElement('div');
  box.innerHTML = '<svg class="winter-hat" viewBox="0 0 24 24">' +
    '<g transform="translate(0 -.6) rotate(-12 12 2) translate(12 2) scale(1.3) translate(-12 -2)">' +
    '<path class="cloth" d="M7.7 1C8.6-3 10.8-7.2 13.6-7.2c2.4 0 4.6 1.6 5.4 5.2L15.6-3.4c.5 1.4.7 2.8.7 4.4z"/>' +
    '<path class="fur" d="M7.4 1.6h9.2"/><circle class="fur" cx="19.2" cy="-1.2" r=".4"/></g></svg>';
  var hat = box.firstChild;

  [canvas, treeSpot, hat].forEach(function (el) {
    el.setAttribute('aria-hidden', 'true');
    header.appendChild(el);
  });

  var calm = window.matchMedia('(prefers-reduced-motion: reduce)');
  var width = 0;
  var height = 0;
  // Where flakes may fall: beside the logo and the links, not behind them.
  var gaps = [];
  // The middle of the tree and of the sleigh, or null without room.
  var tree = null;
  var sleigh = null;
  var heights = [];
  var limits = [];

  var flakes = [];
  var timer = 0;
  var last = 0;
  var clock = 0;
  // Seconds left of each motion.
  var showering = 0;
  var shaking = 0;
  var lights = 0;
  var due = 0;
  var sway = 0;
  // The snow on the branches, 0 to 1.
  var onTree = 1;

  function clamp(x, min, max) {
    return Math.max(min, Math.min(max, x));
  }

  function spread(by) {
    return (Math.random() * 2 - 1) * by;
  }

  function mound(x) {
    return tree === null ? 0 : 3 * Math.exp(-Math.pow((x - tree) / 18, 2));
  }

  // The uneven layer that lies there from the start.
  function firstLayer(x) {
    return 3.4 + 1.5 * Math.sin(x / 47) + 0.9 * Math.sin(x / 19 + 2) + 0.4 * Math.sin(x / 7.3) + mound(x);
  }

  // Falling snow packs down, so it never rises above this.
  function packedLayer(x) {
    return 6.6 + 2.3 * Math.sin(x / 41 + 1) + 1.4 * Math.sin(x / 17) + 0.4 * Math.sin(x / 7.3) + mound(x);
  }

  function depth(x) {
    var i = clamp(Math.round(x / cell), 0, heights.length - 1);
    return Math.min(heights[i], limits[i]);
  }

  function measure() {
    var h = header.getBoundingClientRect();
    var b = brand.getBoundingClientRect();
    var n = nav.getBoundingClientRect();
    var logo = brand.querySelector('img').getBoundingClientRect();
    var from = b.right - h.left + 8;
    var to = n.left - h.left - 4;

    // The page behind a scrollbar that comes or goes is another width.
    width = header.clientWidth;
    height = header.clientHeight;
    gaps = [[0, b.left - h.left - 4], [from, to], [n.right - h.left + 4, width]].filter(function (g) {
      return g[1] > g[0];
    });
    tree = to - from > 50 ? to - Math.min(40, (to - from) / 2) : null;
    sleigh = to - from > 330 ? from + 36 : null;

    var columns = Math.ceil(width / cell) + 1;
    // Lower under the logo and the links.
    limits = [];
    for (var i = 0; i < columns; i++) {
      var x = i * cell;
      var into = Math.min(x - from, to - x);
      limits.push(4.5 + 9 * clamp(into / 40, 0, 1));
      // Only ever grows: a page made narrow and wide again keeps its snow.
      if (heights.length <= i) heights.push(firstLayer(x));
    }

    hat.style.left = logo.left - h.left + (logo.width - 26) / 2 + 'px';
    hat.style.top = logo.top - h.top + 3 + 'px';
    treeSpot.hidden = tree === null;
    if (tree !== null) treeSpot.style.left = tree - 13 + 'px';

    var ratio = window.devicePixelRatio || 1;
    canvas.width = Math.round(width * ratio);
    canvas.height = Math.round(height * ratio);
    ctx.setTransform(ratio, 0, 0, ratio, 0, 0);
    draw();
  }

  function moving() {
    return showering > 0 || shaking > 0 || lights > 0 || flakes.length > 0;
  }

  function wake() {
    if (timer || calm.matches || document.hidden || !moving()) return;
    last = performance.now();
    timer = window.setInterval(tick, frameMs);
  }

  function halt() {
    window.clearInterval(timer);
    timer = 0;
  }

  function tick() {
    var now = performance.now();
    var dt = Math.min(0.06, (now - last) / 1000);
    last = now;
    step(dt);
    draw();
    if (!moving()) halt();
  }

  // A shower under way is not made longer.
  function shower(seconds) {
    if (calm.matches || showering > 0) return;
    showering = seconds;
    wake();
  }

  function shake() {
    if (calm.matches || tree === null) return;
    shaking = shakeTime;
    lights = lightsTime;
    for (var n = Math.round(onTree * 16); n > 0; n--) {
      var from = branches[n % branches.length];
      flakes.push({
        clump: true,
        x: tree + from[0] + spread(from[2]),
        y: height - 2 + from[1],
        vx: from[0] * 1.5 + spread(14),
        vy: -Math.random() * 14,
        r: 1 + Math.random() * 0.9,
        alpha: 0.95,
        phase: 0
      });
    }
    onTree = 0;
    wake();
  }

  function step(dt) {
    clock += dt;
    if (showering > 0) {
      showering = Math.max(0, showering - dt);
      onTree = Math.min(1, onTree + 0.12 * dt);
      // About one flake a second for every 100 px.
      var open = gaps.reduce(function (sum, g) { return sum + g[1] - g[0]; }, 0);
      for (due += (open / 100) * dt; due >= 1; due--) addFlake(Math.random() * open);
    }
    lights = Math.max(0, lights - dt);
    shaking = Math.max(0, shaking - dt);
    sway = shaking > 0 ? sway + (shaking / shakeTime - sway) * 0.4 : 0;
    flakes = flakes.filter(function (f) { return !move(f, dt); });
  }

  function addFlake(along) {
    var g = 0;
    while (g < gaps.length - 1 && along > gaps[g][1] - gaps[g][0]) {
      along -= gaps[g][1] - gaps[g][0];
      g++;
    }
    var r = 1 + Math.random() * 0.9;
    flakes.push({
      clump: false,
      x: gaps[g][0] + along,
      y: -r,
      vx: 0,
      vy: 11 + r * 4 + Math.random() * 3,
      r: r,
      alpha: 0.35 + r * 0.17,
      phase: Math.random() * 6.3
    });
  }

  // Moves a flake and says whether it has landed.
  function move(f, dt) {
    if (f.clump) f.vy += 130 * dt;
    f.y += f.vy * dt;
    f.x += (f.vx + (f.clump ? 0 : Math.cos(clock * 1.3 + f.phase) * 3)) * dt;
    if (f.vy < 0 || f.y < height - depth(f.x)) return false;
    land(f.x, f.r * f.r * (f.clump ? 6 : 9));
    return true;
  }

  // Spreads snow softly around x, less of it the deeper it lies there.
  function land(x, snow) {
    var at = Math.round(x / cell);
    var reach = 8;
    for (var k = 1 - reach; k < reach; k++) {
      var i = at + k;
      if (i < 0 || i >= limits.length) continue;
      var lies = Math.min(heights[i], limits[i]);
      var part = (snow / cell / reach) * (1 - Math.abs(k) / reach);
      heights[i] = Math.min(limits[i], lies + part * clamp(1.3 - (1.3 * lies) / packedLayer(i * cell), 0, 1));
    }
  }

  function dot(x, y, r, color) {
    ctx.fillStyle = color;
    ctx.beginPath();
    ctx.arc(x, y, r, 0, Math.PI * 2);
    ctx.fill();
  }

  function draw() {
    ctx.clearRect(0, 0, width, height);
    if (tree !== null) drawTree(tree, height - Math.max(0, depth(tree) - 2.5));
    flakes.forEach(function (f) {
      ctx.globalAlpha = f.alpha;
      dot(f.x, f.y, f.r, '#dbe7f5');
    });
    ctx.globalAlpha = 1;
    drawSnow();
    if (sleigh !== null) drawSleigh(sleigh, height - depth(sleigh) + 1.5);
  }

  function drawSnow() {
    ctx.beginPath();
    ctx.moveTo(0, height);
    for (var i = 0; i < limits.length; i++) ctx.lineTo(i * cell, height - Math.min(heights[i], limits[i]));
    ctx.lineTo(width, height);
    var shade = ctx.createLinearGradient(0, height - 14, 0, height);
    shade.addColorStop(0, '#f1f6fc');
    shade.addColorStop(0.6, '#dfe9f5');
    shade.addColorStop(1, '#8c9db2');
    ctx.fillStyle = shade;
    ctx.fill();
  }

  function drawTree(x, foot) {
    ctx.save();
    ctx.translate(x, foot);
    ctx.rotate(0.13 * sway * Math.sin(clock * 34));
    ctx.fillStyle = '#6b5544';
    ctx.fillRect(-1.6, -6, 3.2, 8);
    ctx.fillStyle = ctx.strokeStyle = '#2f7a5a';
    ctx.lineWidth = 1.6;
    ctx.lineJoin = ctx.lineCap = 'round';
    ctx.fill(crown);
    ctx.stroke(crown);

    if (onTree > 0.02) {
      ctx.strokeStyle = '#dbe7f5';
      ctx.lineWidth = 1 + onTree * 1.2;
      ctx.beginPath();
      branches.forEach(function (b) {
        ctx.moveTo(b[0] - (b[2] * onTree) / 2, b[1]);
        ctx.lineTo(b[0] + (b[2] * onTree) / 2, b[1]);
      });
      ctx.stroke();
    }

    bulbs.forEach(function (b, n) {
      var lit = lights > 0 ? 0.6 + 0.5 * Math.sin(clock * 11 + n * 2.1) : 0.4;
      var glow = ctx.createRadialGradient(b[0], b[1], 0.8, b[0], b[1], 3 + 3 * lit);
      glow.addColorStop(0, b[2]);
      glow.addColorStop(1, b[2] + '00');
      ctx.globalAlpha = 0.35 + 0.45 * lit;
      dot(b[0], b[1], 3 + 3 * lit, glow);
      ctx.globalAlpha = 1;
      dot(b[0], b[1], 1.2 + 0.4 * lit, b[2]);
      ctx.globalAlpha = lit * 0.9;
      dot(b[0], b[1], 0.8, '#ffffff');
    });
    ctx.restore();
  }

  function drawSleigh(x, foot) {
    ctx.save();
    ctx.translate(x, foot);
    ctx.lineJoin = ctx.lineCap = 'round';
    ctx.fillStyle = '#5b9dff';
    ctx.fillRect(3.6, -15.4, 6, 6.4);
    ctx.fillStyle = '#ffd76a';
    ctx.fillRect(5.9, -15.4, 1.4, 6.4);
    ctx.fillStyle = '#8d6e52';
    ctx.fill(sack);
    ctx.strokeStyle = '#ffd76a';
    ctx.lineWidth = 1.2;
    ctx.beginPath();
    ctx.moveTo(-3.4, -18);
    ctx.lineTo(0.2, -18);
    ctx.stroke();
    ctx.strokeStyle = '#d5dfeb';
    ctx.lineWidth = 1.5;
    ctx.stroke(sleighRunners);
    ctx.fillStyle = '#e5534b';
    ctx.fill(sleighBody);
    ctx.restore();
  }

  hat.addEventListener('click', function () { shower(hatShower); });
  treeSpot.addEventListener('click', shake);

  document.addEventListener('visibilitychange', function () {
    if (document.hidden) halt();
    else wake();
  });

  // What moves when reduced motion is turned on ends at once.
  function still() {
    if (!calm.matches) return;
    halt();
    flakes = [];
    showering = shaking = lights = sway = 0;
    draw();
  }
  if (calm.addEventListener) calm.addEventListener('change', still);

  // Tells the first sizes too. The links move when the font arrives.
  var sizes = new ResizeObserver(measure);
  [header, brand, nav].forEach(function (el) { sizes.observe(el); });

  shower(firstShower);
})();
