const { chromium } = require('playwright');
const { readFileSync } = require('node:fs');

async function main() {
  const [results] = process.argv.slice(2);
  if (!results) throw new Error('Usage: node tools/load-test/grafana.cjs RESULTS');
  const baseline = JSON.parse(readFileSync(results + '/client/baseline.json'));
  const drain = JSON.parse(readFileSync(results + '/client/drain.json'));
  const range = new URLSearchParams({ from: baseline.started, to: drain.finished, timezone: 'utc' });
  const panels = [
    ['services', 3, 'grafana-http-rps', 'HTTP RPS по сервисам'],
    ['services', 5, 'grafana-p95', 'HTTP RT p95 по сервисам'],
    ['services', 11, 'grafana-cpu', 'CPU по сервисам'],
    ['services', 12, 'grafana-memory', 'Память RSS по сервисам'],
    ['integrations', 9, 'grafana-outbox', 'События в outbox'],
    ['integrations', 18, 'grafana-push', 'Очередь push'],
  ];
  const browser = await chromium.launch();
  try {
    const page = await browser.newPage({ viewport: { width: 1400, height: 800 } });
    for (const [dashboard, panel, filename, title] of panels) {
      range.set('viewPanel', 'panel-' + panel);
      const url = 'http://grafana:3000/d/food-platform-' + dashboard + '?' + range;
      const loaded = page.waitForResponse(response => response.url().includes('/api/ds/query') && response.ok());
      await page.goto(url, { waitUntil: 'domcontentloaded' });
      await loaded;
      await page.getByText(title, { exact: true }).first().waitFor({ state: 'visible' });
      await page.locator('canvas').first().waitFor({ state: 'visible' });
      await page.screenshot({ path: results + '/' + filename + '.png' });
    }
  } finally {
    await browser.close();
  }
}

main().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
