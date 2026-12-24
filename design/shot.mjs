// SPDX-License-Identifier: AGPL-3.0-only
//
// Screenshot one local mock file: node shot.mjs <file> <out.png> [width] [height] [hash] [light|dark]
// opens file:// with #hash, playwright from harness/node_modules
import { chromium } from '../harness/node_modules/playwright/index.mjs';

const [file, out, w = '1440', h = '900', hash = '', theme = 'light'] = process.argv.slice(2);
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: Number(w), height: Number(h) } });
await page.goto('file://' + file + (hash ? (hash.startsWith('#') ? hash : '#' + hash) : ''));
await page.evaluate(t => { document.documentElement.dataset.theme = t; }, theme);
await page.waitForTimeout(300);
await page.screenshot({ path: out });
await browser.close();
