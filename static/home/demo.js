import { openPair, drawPair } from '/demo/pair.js';

const demo = document.querySelector('#demo');
const stage = demo.querySelector('.stage');
const slider = demo.querySelector('#split');
const badges = demo.querySelectorAll('[data-split]');
const scenes = demo.querySelectorAll('[data-scene]');
const descriptions = {
  alpine: 'A cabin beside an alpine lake',
  coast: 'A lighthouse above a bay with three sailboats',
  desert: 'A winding river between desert mesas'
};

// Derive the cold request plan from this file's index. The live decoder
// may already have some blocks from the last scene, or a full HTTP 200.
const inspector = document.querySelector('.inspector');
const picks = inspector.querySelectorAll('[data-pick]');
const landscapeHeader = 107;
function showRanges(file, name) {
  const blocks = [{ from: 0, to: file.table.from }, ...file.blocks()];
  const required = new Set([blocks[0], file.table]);
  for (let i = file.index(name, 'light')[0]; i >= 0; i = file.frames[i].parent) {
    required.add(file.frames[i].data);
  }
  const runs = [];
  let bytes = 0;
  const bar = inspector.querySelector('.blocks');
  bar.replaceChildren();
  for (const block of blocks) {
    const size = block.to - block.from;
    const segment = document.createElement('i');
    segment.style.flexGrow = size;
    segment.classList.toggle('used', required.has(block));
    bar.append(segment);
    if (!required.has(block)) continue;
    bytes += size;
    const last = runs.at(-1);
    // The header is a separate request. Adjacent data blocks share one.
    if (runs.length > 1 && last.to === block.from) last.to = block.to;
    else runs.push({ from: block.from, to: block.to });
  }
  inspector.querySelector('#needed').textContent = kb(bytes);
  inspector.querySelector('#requests').textContent = runs.map(({from, to}) =>
    'Range: bytes=' + from + '-' + (to - 1)).join('\n');
  for (const button of picks) button.setAttribute('aria-pressed', String(button.dataset.pick === name));
}
for (const button of picks) {
  button.addEventListener('click', () => showScene(button.dataset.pick));
}

function compare(value) {
  slider.value = value;
  stage.toggleAttribute('data-full', value === 0 || value === 100);
  slider.setAttribute('aria-valuetext', value + '% light, ' + (100 - value) + '% dark');
  stage.style.setProperty('--split', value + '%');
  for (const button of badges) {
    const full = button.dataset.split === String(value);
    button.setAttribute('aria-pressed', String(full));
    button.lastChild.textContent = full ? 'Split' : button.dataset.split === '100' ? 'Light' : 'Dark';
    button.title = full ? 'Return to split view' : 'Show ' + button.textContent.toLowerCase() + ' mode';
  }
}

slider.addEventListener('input', () => compare(slider.valueAsNumber));
slider.addEventListener('dblclick', () => compare(50));
for (const badge of badges) {
  badge.addEventListener('click', () => compare(slider.value === badge.dataset.split ? 50 : Number(badge.dataset.split)));
}

// Share the header, palette and parent frames across scene changes. A slow
// response to an earlier selection must never paint over a newer selection.
let landscapes, turn = 0;
async function showScene(name) {
  const request = ++turn;
  const error = demo.querySelector('.error');
  error.hidden = true;
  const notice = inspector.querySelector('.error');
  notice.hidden = true;
  stage.setAttribute('aria-busy', 'true');
  try {
    landscapes ??= openPair('/home/landscapes.pair', { firstBytes: landscapeHeader });
    const file = await landscapes;
    await Promise.all(['light', 'dark'].map(mode => file.load(name, mode)));
    if (request !== turn) return;
    drawPair(file, demo.querySelector('#day'), name, 'light');
    drawPair(file, demo.querySelector('#night'), name, 'dark');
    showRanges(file, name);
    stage.classList.remove('failed');
    for (const scene of scenes) scene.setAttribute('aria-pressed', String(scene.dataset.scene === name));
    demo.querySelector('#description').textContent = descriptions[name] + ' in daylight and moonlight.';
    slider.disabled = false;
    for (const badge of badges) badge.disabled = false;
  } catch (err) {
    if (request !== turn) return;
    landscapes = null;
    stage.classList.add('failed');
    notice.textContent = 'Unable to load the scene. Try again.';
    notice.hidden = false;
    error.textContent = 'Could not load the scene. Choose a landscape to try again.';
    error.hidden = false;
    console.error(err);
  } finally {
    if (request === turn) stage.removeAttribute('aria-busy');
  }
}
for (const scene of scenes) {
  scene.addEventListener('click', () => showScene(scene.dataset.scene));
}
compare(50);

const example = document.querySelector('.example');
const theme = example.querySelector('.switch');
const frames = Array.from(example.querySelectorAll('.frames button'));
const states = frames.map(button => button.querySelector('span').textContent);
const kb = bytes => (bytes / 1000).toFixed(1) + ' KB';
let dialogs, previewMode, index = 0, dark = false, change = 0;

// All previews come from dialogs.pair. The labels measure the source PNGs,
// so comparing their sizes doesn't require downloading the original files.
function renderPreviews(file, mode) {
  const scratch = document.createElement('canvas');
  let total = 0;
  frames.forEach((button, i) => {
    drawPair(file, scratch, i, mode);
    const thumb = button.querySelector('canvas');
    const ctx = thumb.getContext('2d');
    ctx.imageSmoothingQuality = 'high';
    ctx.drawImage(scratch, 0, 0, thumb.width, thumb.height);
    const bytes = Number(button.dataset[mode]);
    total += bytes;
    button.querySelector('small').textContent = kb(bytes);
  });
  example.querySelector('#subtotal').textContent = kb(total);
  previewMode = mode;
}

for (const [i, button] of frames.entries()) {
  button.addEventListener('click', () => {
    index = i;
    showDialog();
  });
}

async function showDialog() {
  const request = ++change;
  const error = example.querySelector('.error');
  const mode = dark ? 'dark' : 'light';
  const image = index;
  error.hidden = true;
  try {
    const file = await loadDialogs();
    if (request !== change) return;
    if (previewMode !== mode) renderPreviews(file, mode);
    frames.forEach((button, i) => button.setAttribute('aria-pressed', String(i === image)));
    const canvas = example.querySelector('#dialog');
    drawPair(file, canvas, image, mode);
    canvas.setAttribute('aria-label', 'Export dialog, ' + states[image] + ', ' + mode + ' mode');
    example.querySelector('#state').textContent = (image + 1) + ' / ' + states.length + ' · ' + states[image];
    theme.setAttribute('aria-pressed', String(dark));
  } catch (err) {
    if (request !== change) return;
    dialogs = previewMode = null;
    error.textContent = 'Preview unavailable. Use the arrows to try another screenshot.';
    error.hidden = false;
    console.error(err);
  }
}
theme.addEventListener('click', () => {
  dark = !dark;
  showDialog();
});
for (const button of example.querySelectorAll('.step')) {
  button.addEventListener('click', () => {
    const step = button.classList.contains('next') ? 1 : -1;
    index = (index + step + states.length) % states.length;
    showDialog();
  });
}

// The opening and the interactive comparison use the same file and decoder.
async function loadDialogs() {
  dialogs ??= openPair('/demo/dialogs.pair', { firstBytes: 32768 });
  const file = await dialogs;
  await Promise.all(frames.map((_, i) => file.load(i)));
  return file;
}

const story = document.querySelector('.story');
const play = story.querySelector('.play');
const steps = story.querySelectorAll('.chapters button');
const beats = [
  ['Your first screenshot', '97.9 KB'],
  ['One row selected', '+97.8 KB'],
  ['6 steps × 2 themes', '1,162.7 KB'],
  ['1 lossless PAIR file', '25.4 KB']
];
const reduced = matchMedia('(prefers-reduced-motion: reduce)');
let timer, position = 0, storyFile;

function paintStep(i) {
  position = i;
  story.dataset.step = i;
  steps.forEach((button, n) => button.setAttribute('aria-pressed', String(i === n)));
  story.querySelector('#beat').textContent = beats[i][0];
  story.querySelector('#cost').textContent = beats[i][1];
  const shot = story.querySelector('#shot');
  if (i !== 2) drawPair(storyFile, shot, i === 0 ? 0 : 3, 'light');
  if (i === 3) drawPair(storyFile, story.querySelector('#alternate'), 3, 'dark');
  const grid = story.querySelector('.contact');
  if (i === 2 && !grid.childElementCount) {
    const scratch = document.createElement('canvas');
    for (const mode of ['light', 'dark']) {
      frames.forEach((_, n) => {
        drawPair(storyFile, scratch, n, mode);
        const tile = document.createElement('canvas');
        tile.width = 300;
        tile.height = 200;
        tile.getContext('2d').drawImage(scratch, 0, 0, 300, 200);
        tile.style.animationDelay = grid.childElementCount * 40 + 'ms';
        grid.append(tile);
      });
    }
  }
}

function setPlaying(on) {
  clearTimeout(timer);
  timer = null;
  play.textContent = position === steps.length - 1 ? 'Replay' : on ? 'Pause' : 'Play';
  if (on && position < steps.length - 1) {
    timer = setTimeout(() => {
      paintStep(position + 1);
      setPlaying(true);
    }, [1800, 2800, 3200][position]);
  }
}
async function startStory() {
  const error = story.querySelector('.error');
  error.hidden = true;
  play.disabled = true;
  try {
    storyFile = await loadDialogs();
    for (const button of steps) button.disabled = false;
    paintStep(reduced.matches ? 3 : 0);
    setPlaying(!reduced.matches && !document.hidden);
  } catch (err) {
    dialogs = null;
    play.textContent = 'Retry';
    error.textContent = 'Could not load the guide.';
    error.hidden = false;
    console.error(err);
  } finally {
    play.disabled = false;
  }
}
steps.forEach((button, i) => button.addEventListener('click', () => {
  paintStep(i);
  setPlaying(false);
}));
play.addEventListener('click', () => {
  if (!storyFile) return startStory();
  if (position === steps.length - 1) paintStep(0);
  setPlaying(!timer);
});
reduced.addEventListener('change', () => {
  if (reduced.matches && storyFile) setPlaying(false);
});
document.addEventListener('visibilitychange', () => {
  if (document.hidden && storyFile) setPlaying(false);
});
startStory();

async function showColours() {
  const canvas = document.querySelector('#pigment');
  const status = document.querySelector('#profile-status');
  const options = document.querySelectorAll('[data-space]');
  try {
    const file = await openPair('/home/reds.pair');
    await file.load(0);
    const [w, h] = file.size(0);
    canvas.width = w;
    canvas.height = h;
    const ctx = canvas.getContext('2d', { colorSpace: 'display-p3' });
    const wide = ctx.getContextAttributes?.().colorSpace === 'display-p3' && matchMedia('(color-gamut: p3)').matches;
    function render(space) {
      canvas.setAttribute('aria-label', space === 'srgb' ? 'Solid red after conversion to sRGB' :
        space === 'reveal' ? 'PAIR in enhanced contrast' : 'PAIR drawn with two Display P3 reds');
      if (space === 'original') {
        drawPair(file, canvas, 0);
        status.textContent = wide
          ? 'Two reds in the file. Look for the faint word PAIR.'
          : 'This display or browser may show one red. Reveal the word to check the stored pixels.';
      } else {
        const reveal = space === 'reveal';
        const pixels = file.rgba(0, 0, reveal ? 'original' : 'srgb');
        // Exaggerate the difference only in the explicitly labelled reveal.
        if (reveal) {
          for (let i = 0; i < pixels.length; i += 4) {
            if (pixels[i] !== 255) pixels.set([255, 242, 205], i);
          }
        }
        ctx.putImageData(new ImageData(pixels, w, h), 0, 0);
        status.textContent = reveal
          ? 'Contrast enhanced. The pale letters mark the second P3 red.'
          : 'Both reds convert to #FF0000 in sRGB. The word disappears.';
      }
      for (const button of options) button.setAttribute('aria-pressed', String(button.dataset.space === space));
    }
    for (const button of options) {
      button.disabled = false;
      button.addEventListener('click', () => render(button.dataset.space));
    }
    render(wide ? 'original' : 'reveal');
  } catch (err) {
    status.textContent = 'The colour sample could not be loaded.';
    console.error(err);
  }
}

function whenNear(element, start) {
  if (!('IntersectionObserver' in window)) return start();
  const observer = new IntersectionObserver(entries => {
    if (entries.some(entry => entry.isIntersecting)) {
      observer.disconnect();
      start();
    }
  }, { rootMargin: '250px' });
  observer.observe(element);
}
whenNear(example, () => {
  for (const button of example.querySelectorAll('button')) button.disabled = false;
  showDialog();
});
whenNear(demo, () => {
  for (const button of scenes) button.disabled = false;
  if (!landscapes) showScene('alpine');
});
whenNear(inspector, () => {
  for (const button of picks) button.disabled = false;
  if (!landscapes) showScene('alpine');
});
whenNear(document.querySelector('.profile'), showColours);

const copy = document.querySelector('.copy-code');
if (navigator.clipboard?.writeText) {
  copy.hidden = false;
  let timer;
  copy.addEventListener('click', async () => {
    const status = document.querySelector('#copied');
    try {
      await navigator.clipboard.writeText(document.querySelector('pre code').textContent);
      status.textContent = 'Commands copied';
    } catch {
      status.textContent = 'Select the commands above to copy them.';
    }
    clearTimeout(timer);
    timer = setTimeout(() => { status.textContent = ''; }, 3000);
  });
}
