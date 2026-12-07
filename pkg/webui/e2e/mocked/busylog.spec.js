'use strict';

const { test, expect } = require('./fixtures');

// A busy log once froze the page for seconds at a time as it neared the trim.
test('a busy log stays responsive and bounded', async ({ page, backend }) => {
  test.setTimeout(90e3);
  await page.getByRole('button', { name: 'Logs' }).click();
  await expect.poll(() => backend.logClients.size).toBe(1);
  let n = 0;
  const timer = setInterval(() => {
    const lines = [];
    for (let i = 0; i < 10; i++) {
      n++;
      lines.push(n % 10 === 0
        ? `\x1b[32m${n} GET /index.php 200\x1b[0m`
        : `${n} [debug] app.request: Matched route "foo_bar" with params {"id": 42, "slug": "x"}`);
    }
    backend.logLines(lines);
  }, 25);
  let slowest = 0;
  const end = Date.now() + 25e3;
  try {
    while (Date.now() < end) {
      await new Promise((r) => setTimeout(r, 500));
      const t0 = Date.now();
      await page.evaluate(() => 0);
      slowest = Math.max(slowest, Date.now() - t0);
    }
  } finally {
    clearInterval(timer);
  }
  expect(n).toBeGreaterThan(5000);
  expect(slowest).toBeLessThan(1500);
  const chars = await page.evaluate(() => document.querySelector('.logs-output').textContent.length);
  expect(chars).toBeLessThanOrEqual(400000);
  // A batch is a block, and its last newline adds no empty line.
  const [withNewline, without] = await page.evaluate(() => ['x\n', 'x'].map((t) => {
    const chunk = document.querySelector('.logs-output .chunk').cloneNode();
    chunk.textContent = t;
    document.querySelector('.logs-output').append(chunk);
    return chunk.getBoundingClientRect().height;
  }));
  expect(withNewline).toBe(without);
});
