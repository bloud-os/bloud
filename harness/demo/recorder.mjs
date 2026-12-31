// SPDX-License-Identifier: AGPL-3.0-only
//
// The browser recorder behind the demo check. It draws a cursor, a click ripple,
// and a caption over the page, captures the viewport as JPEG frames, and encodes
// them into an MP4 and a GIF with ffmpeg.
//
// A plain Node script drives the UI slowly enough for a viewer to follow. The
// recorder captures whatever page is active, so a popup that opens during the
// flow continues the same timeline without a cut.

import { spawnSync } from 'node:child_process';
import {
  copyFileSync,
  existsSync,
  linkSync,
  mkdirSync,
  mkdtempSync,
  rmSync,
  statSync,
} from 'node:fs';
import { writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

export const DEFAULT_VIEWPORT = { width: 1280, height: 720 };
const FPS = 30;
const TAIL_MS = 1_500;

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

/**
 * The overlay that runs in every page and frame of the browser context.
 *
 * A manual popover lives in the top layer, so the overlay draws above an open
 * modal dialog and its backdrop. Each update raises it again, because a dialog
 * that opens later enters the top layer above it.
 */
function demoOverlay() {
  if (window.top !== window) return;
  const install = () => {
    if (document.getElementById('__bloud_demo_layer')) return;
    const style = document.createElement('style');
    style.textContent = `
      #__bloud_demo_layer {
        position: fixed !important; inset: 0 !important; width: 100vw !important; height: 100vh !important;
        max-width: none !important; max-height: none !important; margin: 0 !important; padding: 0 !important;
        border: 0 !important; background: transparent !important; overflow: visible !important;
        pointer-events: none !important;
      }
      #__bloud_demo_cursor {
        position: fixed; left: 0; top: 0; width: 24px; height: 24px; z-index: 2147483647;
        pointer-events: none; will-change: transform; filter: drop-shadow(0 2px 3px rgba(0,0,0,.35));
      }
      #__bloud_demo_cursor svg { display: block; width: 24px; height: 24px; }
      #__bloud_demo_ripple {
        position: fixed; left: 0; top: 0; width: 34px; height: 34px; margin: -17px 0 0 -17px;
        border-radius: 50%; border: 2px solid rgba(255,255,255,.95);
        background: rgba(255,255,255,.35); box-shadow: 0 0 0 2px rgba(0,0,0,.25);
        z-index: 2147483646; pointer-events: none; opacity: 0;
      }
      #__bloud_demo_ripple.go { animation: __bloud_ripple 450ms ease-out; }
      @keyframes __bloud_ripple {
        0% { opacity: .95; transform: scale(.4); }
        100% { opacity: 0; transform: scale(1.6); }
      }
      #__bloud_demo_caption {
        position: fixed; left: 50%; bottom: 100px; transform: translate(-50%, 12px);
        max-width: 86vw; padding: 11px 22px; border-radius: 999px;
        border: 1px solid rgba(255,255,255,.16);
        background: rgba(15,15,17,.88); color: #fff;
        font: 500 20px/1.35 -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Helvetica, Arial, sans-serif;
        letter-spacing: -.005em; text-align: center; white-space: nowrap;
        box-shadow: 0 8px 24px rgba(0,0,0,.24); backdrop-filter: blur(8px);
        opacity: 0; transition: opacity 220ms ease, transform 220ms ease;
        z-index: 2147483647; pointer-events: none;
      }
      #__bloud_demo_caption.show { opacity: 1; transform: translate(-50%, 0); }
    `;
    (document.head || document.documentElement).appendChild(style);

    const layer = document.createElement('div');
    layer.id = '__bloud_demo_layer';
    layer.setAttribute('popover', 'manual');
    const cursor = document.createElement('div');
    cursor.id = '__bloud_demo_cursor';
    cursor.innerHTML =
      '<svg viewBox="0 0 24 24"><path d="M5 3l14 8.5-6.2 1.2L10.5 19z" fill="#fff" stroke="#111" stroke-width="1.6" stroke-linejoin="round"/></svg>';
    const ripple = document.createElement('div');
    ripple.id = '__bloud_demo_ripple';
    const caption = document.createElement('div');
    caption.id = '__bloud_demo_caption';
    layer.append(cursor, ripple, caption);
    (document.body || document.documentElement).appendChild(layer);
    const raise = () => {
      try {
        if (layer.matches(':popover-open')) layer.hidePopover();
        layer.showPopover();
      } catch {
        // The Popover API is absent; the overlay stays in the normal flow.
      }
    };
    raise();

    const KEY = '__bloud_demo_cursor';
    let x = window.innerWidth * 0.55;
    let y = window.innerHeight * 0.6;
    try {
      const saved = JSON.parse(window.localStorage.getItem(KEY) ?? 'null');
      if (saved && typeof saved.x === 'number' && typeof saved.y === 'number') {
        x = saved.x;
        y = saved.y;
      }
    } catch {
      // Storage is unavailable on some origins; the default position is fine.
    }
    const place = () => {
      cursor.style.transform = `translate(${x - 4}px, ${y - 3}px)`;
    };
    place();
    requestAnimationFrame(() => {
      cursor.style.transition = 'transform 320ms cubic-bezier(0.22, 0.8, 0.3, 1)';
    });

    window.__demo = {
      moveTo(px, py) {
        x = px;
        y = py;
        place();
        raise();
        try {
          window.localStorage.setItem(KEY, JSON.stringify({ x, y }));
        } catch {
          // Storage is unavailable; the position still moves on this page.
        }
      },
      click(px, py) {
        x = px;
        y = py;
        place();
        raise();
        ripple.style.left = `${px}px`;
        ripple.style.top = `${py}px`;
        ripple.classList.remove('go');
        void ripple.offsetWidth;
        ripple.classList.add('go');
      },
      caption(text) {
        if (text) {
          caption.textContent = text;
          caption.classList.add('show');
        } else {
          caption.classList.remove('show');
        }
        raise();
      },
    };
  };
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', install);
  } else {
    install();
  }
}

/**
 * Start a recording session over one browser context.
 *
 * The caller drives the UI through the returned helpers so the cursor lands on
 * each control, and names the active page when a popup takes the screen.
 */
export function createRecorder(page, options = {}) {
  const viewport = options.viewport ?? DEFAULT_VIEWPORT;
  const frameIntervalMs = options.frameIntervalMs ?? 45;

  let active = page;
  let capturing = false;
  let capturePromise = null;
  let frameNo = 0;
  let dir = null;
  let dropBefore = Date.now();
  let currentCaption = '';
  const frames = [];
  const fastSegments = [];

  async function ensureOverlay(target = active) {
    await target
      .waitForFunction(() => Boolean(window.__demo), null, { timeout: 15_000 })
      .catch(() => {});
  }

  /** Re-draw the current caption after a navigation or in a new page. */
  async function sync(target = active) {
    await ensureOverlay(target);
    if (currentCaption) {
      await target
        .evaluate((text) => window.__demo?.caption(text), currentCaption)
        .catch(() => {});
    }
  }

  async function caption(text, holdMs = 0, target = active) {
    currentCaption = text;
    await ensureOverlay(target);
    await target
      .evaluate((value) => window.__demo?.caption(value), text)
      .catch(() => {});
    if (holdMs) await sleep(holdMs);
  }

  async function moveTo(locator, { fx = 0.5, fy = 0.5, target = active } = {}) {
    await locator.waitFor({ state: 'visible', timeout: 30_000 });
    await ensureOverlay(target);
    const box = await locator.boundingBox();
    if (!box) throw new Error('the target has no box on screen');
    const x = Math.round(box.x + box.width * fx);
    const y = Math.round(box.y + box.height * fy);
    await target.evaluate((p) => window.__demo?.moveTo(p.x, p.y), { x, y });
    await sleep(380);
    return { x, y };
  }

  async function click(locator, { fx = 0.5, fy = 0.5, target = active } = {}) {
    const { x, y } = await moveTo(locator, { fx, fy, target });
    await target.evaluate((p) => window.__demo?.click(p.x, p.y), { x, y });
    await sleep(130);
    await locator.click({ timeout: 30_000 });
  }

  async function typeInto(locator, text, { delay = 75, target = active } = {}) {
    await moveTo(locator, { fx: 0.55, fy: 0.5, target });
    await locator.click();
    await locator.pressSequentially(text, { delay });
  }

  async function captureLoop() {
    while (capturing) {
      const t = Date.now();
      let buf = null;
      try {
        buf = await active.screenshot({ type: 'jpeg', quality: 85 });
      } catch {
        // A navigation can tear a capture; the next tick tries again.
      }
      if (buf && capturing) {
        frameNo += 1;
        const file = join(dir, `f-${String(frameNo).padStart(6, '0')}.jpg`);
        await writeFile(file, buf);
        frames.push({ t, file });
      }
      const rest = frameIntervalMs - (Date.now() - t);
      if (rest > 0) await sleep(rest);
    }
  }

  return {
    /** Create the frame directory and start capturing the active page. */
    async start() {
      dir = mkdtempSync(join(tmpdir(), 'bloud-demo-'));
      mkdirSync(join(dir, 'seq'));
      await page.setViewportSize(viewport);
      await page.context().addInitScript(demoOverlay);
      await page.evaluate(demoOverlay).catch(() => {});
      capturing = true;
      capturePromise = captureLoop();
    },

    /** Stop capturing after the current frame. */
    async stop() {
      capturing = false;
      await capturePromise?.catch(() => {});
    },

    /** The next page that takes the screen, such as a popup. */
    usePage(target) {
      active = target;
    },

    /** Drop the frames captured before this wall-clock time. */
    skipBefore(timeMs) {
      dropBefore = timeMs;
    },

    /** Compress the frame range to `targetMs` in the encoded output. */
    addFastSegment(start, end, targetMs) {
      if (end > start) fastSegments.push({ start, end, targetMs });
    },

    sync,
    caption,
    moveTo,
    click,
    typeInto,

    get frameCount() {
      return frames.length;
    },

    get framesDir() {
      return dir;
    },

    /**
     * Encode the captured frames into an MP4 and a GIF in `outDir`.
     *
     * Each source frame contributes its real duration, scaled inside a fast
     * segment so an install wait plays in a few seconds. The rest plays at real
     * speed. Throws when ffmpeg is missing or returns nonzero.
     */
    encode({ outDir, mp4Name = 'bloud-demo.mp4', gifName = 'bloud-demo.gif' }) {
      const probe = spawnSync('ffmpeg', ['-version'], { encoding: 'utf8' });
      if (probe.error) throw new Error(`ffmpeg is unavailable: ${probe.error.message}`);
      const seqDir = join(dir, 'seq');
      const factors = fastSegments.map((s) => ({
        start: s.start,
        end: s.end,
        factor: Math.max(0.04, Math.min(1, s.targetMs / Math.max(1, s.end - s.start))),
      }));

      let outMs = 0;
      let emitted = 0;
      for (let i = 0; i < frames.length; i += 1) {
        const frame = frames[i];
        if (frame.t < dropBefore) continue;
        const next = i + 1 < frames.length ? frames[i + 1].t : frame.t + TAIL_MS;
        const raw = Math.max(0, next - frame.t);
        const fast = factors.find((s) => frame.t >= s.start && frame.t < s.end);
        outMs += raw * (fast ? fast.factor : 1);
        const target = Math.max(1, Math.floor((outMs / 1000) * FPS));
        while (emitted < target) {
          emitted += 1;
          const to = join(seqDir, `${String(emitted).padStart(5, '0')}.jpg`);
          try {
            linkSync(frame.file, to);
          } catch {
            copyFileSync(frame.file, to);
          }
        }
      }
      if (emitted === 0) throw new Error('no frames were captured');

      const mp4 = join(outDir, mp4Name);
      const gif = join(outDir, gifName);
      runFfmpeg([
        '-y', '-hide_banner', '-loglevel', 'error',
        '-framerate', String(FPS), '-i', join(seqDir, '%05d.jpg'),
        '-c:v', 'libx264', '-preset', 'medium', '-crf', '20',
        '-pix_fmt', 'yuv420p', '-movflags', '+faststart', mp4,
      ]);
      runFfmpeg([
        '-y', '-hide_banner', '-loglevel', 'error', '-i', mp4,
        '-filter_complex',
        'fps=12,scale=880:-1:flags=lanczos,split[s0][s1];' +
          '[s0]palettegen=max_colors=160:stats_mode=diff[p];' +
          '[s1][p]paletteuse=dither=bayer:bayer_scale=3:diff_mode=rectangle',
        '-loop', '0', gif,
      ]);
      const sizeOf = (path) => (existsSync(path) ? statSync(path).size : 0);
      return {
        mp4,
        gif,
        frames: frames.length,
        emitted,
        durationMs: outMs,
        mp4Bytes: sizeOf(mp4),
        gifBytes: sizeOf(gif),
      };
    },

    /** Remove the captured frames. */
    dispose() {
      if (dir) rmSync(dir, { recursive: true, force: true });
    },
  };
}

function runFfmpeg(args) {
  const result = spawnSync('ffmpeg', args, { encoding: 'utf8' });
  if (result.status !== 0) {
    throw new Error(`ffmpeg failed: ${(result.stderr || result.error?.message || '').trim()}`);
  }
}
