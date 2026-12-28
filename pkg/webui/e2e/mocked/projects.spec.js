'use strict';

const { test, expect, running, stopped, detail, nthPost, reload } = require('./fixtures');

test('lists projects and selects the first', async ({ page }) => {
  const items = page.locator('#project-list li');
  await expect(items).toHaveCount(2);
  await expect(items.nth(0)).toContainText('d11');
  await expect(items.nth(0)).toContainText('https://d11.ddev.site');
  await expect(items.nth(0).locator('.dot')).toHaveClass(/running/);
  await expect(items.nth(1)).toContainText('stopped');
  await expect(items.nth(0)).toHaveClass(/selected/);
  await expect(page.locator('.detail-head h1')).toContainText('d11');
  await expect(page.locator('#status-text')).toHaveText('All services running');
  await expect(page.getByRole('img', { name: 'DDEV' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'experimental' })).toHaveAttribute('href', 'https://docs.ddev.com/en/stable/users/usage/gui/');
});

test('filters by name, type and status', async ({ page }) => {
  const items = page.locator('#project-list li');
  await page.keyboard.press('/');
  await expect(page.locator('#filter')).toBeFocused();
  await page.keyboard.type('word');
  await expect(items).toHaveCount(1);
  await expect(items).toContainText('wp');
  await page.locator('#filter').fill('running');
  await expect(items).toHaveCount(1);
  await expect(items).toContainText('d11');
  await page.locator('#filter').fill('nothing-matches');
  await expect(items).toHaveCount(0);
  // As in `ddev tui`, the letters may be apart, and the matched ones stand out.
  await page.locator('#filter').fill('wrdprs');
  await expect(items).toHaveCount(1);
  await expect(items).toContainText('wp');
  await page.locator('#filter').fill('wp');
  await expect(items.locator('.name mark')).toHaveText(['w', 'p']);
  // Letters spread over the name, type and status match nothing: d of d11,
  // r of drupal11, n of running.
  await page.locator('#filter').fill('drn');
  await expect(items).toHaveCount(0);
  // A typo still finds the project.
  await page.locator('#filter').fill('d111');
  await expect(items).toHaveCount(1);
  await expect(items).toContainText('d11');
});

test('shows a running project', async ({ page }) => {
  const toolbar = page.locator('.toolbar');
  await expect(toolbar.getByRole('button', { name: 'Stop', exact: true })).toBeEnabled();
  await expect(toolbar.getByRole('link', { name: 'Open site' })).toHaveAttribute('href', 'https://d11.ddev.site');
  await expect(toolbar.getByRole('link', { name: 'Mailpit' })).toHaveAttribute('href', 'https://d11.ddev.site:8026');
  await expect(toolbar.getByRole('link', { name: 'XHGui' })).toHaveCount(0);
  await expect(page.locator('.detail-head .url')).toContainText('https://d11.ddev.site');
  for (const link of await toolbar.getByRole('link').all()) {
    await expect(link).toHaveAttribute('target', '_blank');
    await expect(link).toHaveAttribute('rel', 'noopener noreferrer');
  }
  const detail = page.locator('#detail');
  await expect(detail.getByRole('link', { name: 'https://127.0.0.1:32770' })).toBeVisible();
  await expect(detail.locator('table.kv')).toContainText('mariadb 11.8');
  await expect(detail).toContainText('Mutagen');
  await expect(detail.getByText('ddev ssh d11', { exact: true })).toBeVisible();
});

test('shows the URLs of web_extra_exposed_ports', async ({ page, backend }) => {
  const toolbar = page.locator('.toolbar');
  await expect(toolbar.getByRole('button', { name: 'Open another URL' })).toHaveCount(0);

  backend.desktop = true;
  backend.details.d11.describe.extra_urls = [{ name: 'astro-dev', url: 'https://d11.ddev.site:4321', container_port: 4321 }];
  await reload(page);
  await expect(toolbar.getByRole('link', { name: 'Open site' })).toHaveAttribute('href', 'https://d11.ddev.site');
  await toolbar.getByRole('button', { name: 'Open another URL' }).click();
  await page.locator('.menu').getByRole('menuitem', { name: 'astro-dev' }).click();
  expect(await nthPost(backend, 1)).toMatchObject({ path: '/api/open-url', form: { url: 'https://d11.ddev.site:4321' } });

  await toolbar.getByRole('button', { name: 'More actions' }).click();
  await expect(page.locator('.menu').getByRole('menuitem', { name: 'Copy astro-dev URL' })).toBeVisible();
  await page.keyboard.press('Escape');

  const detail = page.locator('#detail');
  await expect(detail.locator('.url-list li').first()).toHaveText(/astro-dev\s*https:\/\/d11\.ddev\.site:4321/);
  await page.getByRole('button', { name: 'Services', exact: true }).click();
  const row = detail.locator('table.grid tr', { hasText: 'astro-dev' });
  await expect(row.getByRole('link', { name: 'https://d11.ddev.site:4321' })).toBeVisible();
  await expect(row).toContainText('web:4321');
});

test('tells apart several URLs of one web_extra_exposed_ports entry', async ({ page, backend }) => {
  backend.details.d11.describe.extra_urls = [
    { name: 'vite', url: 'https://d11.ddev.site:5173', container_port: 5173 },
    { name: 'vite', url: 'https://vite.d11.ddev.site', container_port: 5173 },
  ];
  await reload(page);
  const toolbar = page.locator('.toolbar');
  await toolbar.getByRole('button', { name: 'Open another URL' }).click();
  await expect(page.locator('.menu').getByRole('menuitem', { name: 'vite (vite.d11.ddev.site)' })).toBeVisible();
  await page.keyboard.press('Escape');
  await toolbar.getByRole('button', { name: 'More actions' }).click();
  await expect(page.locator('.menu').getByRole('menuitem', { name: 'Copy vite (d11.ddev.site:5173) URL' })).toBeVisible();
});

test('shows a stopped project', async ({ page }) => {
  await page.locator('#project-list li', { hasText: 'wp' }).click();
  await expect(page.locator('.detail-head h1')).toContainText('wp');
  const toolbar = page.locator('.toolbar');
  await expect(toolbar.getByRole('button', { name: 'Start', exact: true })).toBeEnabled();
  await expect(toolbar.getByRole('link', { name: 'Open site' })).toHaveCount(0);
  await expect(toolbar.getByRole('link', { name: 'Mailpit' })).toHaveCount(0);
  await expect(page.locator('.callout')).toContainText('wp is stopped.');
  await expect(page.locator('#detail')).not.toContainText('Mutagen');
  await expect(page.getByRole('switch', { name: /Xdebug/ })).toBeDisabled();
  await expect(page.getByRole('switch', { name: /XHGui/ })).toBeDisabled();
  await expect(page.getByText('ddev ssh wp', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Database' }).click();
  await expect(page.locator('tr', { hasText: 'From the host' })).toContainText('start the project');
  // A path with a space is quoted for the shell.
  await expect(page.getByText("cd '/home/me/projects/my wp' && ddev mysql")).toBeVisible();
});

// Windows PowerShell 5.1, the Windows default, has no &&.
test('copied commands for a Windows path use PowerShell syntax', async ({ page, backend }) => {
  const win = { ...stopped, approot: "C:\\Users\\me\\o'neil site" };
  backend.setProjects([running, win]);
  backend.details.wp = detail(win);
  await page.locator('#project-list li', { hasText: 'wp' }).click();
  await page.getByRole('button', { name: 'Database' }).click();
  await expect(page.getByText("cd 'C:\\Users\\me\\o''neil site'; ddev mysql")).toBeVisible();
  await expect(page.getByText("cd 'C:\\Users\\me\\o''neil site'; ddev export-db --file=db.sql.gz")).toBeVisible();
});

test('shows services and database details', async ({ page }) => {
  await page.getByRole('button', { name: 'Services', exact: true }).click();
  const rows = page.locator('table.grid tr');
  await expect(rows).toHaveCount(4);
  await expect(rows.nth(1)).toContainText('web');
  await expect(rows.nth(1)).toContainText('80→32769');
  await expect(rows.nth(2)).toContainText('db');
  await expect(rows.nth(3)).toContainText('Pass: <none>');

  await page.getByRole('button', { name: 'Database' }).click();
  const db = page.locator('#detail .cards');
  await expect(db).toContainText('db:3306');
  await expect(db).toContainText('ddev-d11-db:3306');
  await expect(db).toContainText('127.0.0.1:32771');
  await expect(db).toContainText('ddev mysql');
});

test('remembers the tab across projects', async ({ page }) => {
  await page.getByRole('button', { name: 'Snapshots' }).click();
  await page.locator('#project-list li', { hasText: 'wp' }).click();
  await expect(page.getByRole('button', { name: 'Snapshots' })).toHaveClass(/active/);
  await expect(page.locator('table.grid')).toContainText('wp_new');
});

test('updates when the status changes', async ({ page, backend }) => {
  backend.setProjects([running, { ...stopped, status: 'running', url: 'https://wp.ddev.site' }]);
  await expect(page.locator('#project-list li', { hasText: 'wp' })).toContainText('https://wp.ddev.site');
  backend.setProjects([running]);
  await expect(page.locator('#project-list li')).toHaveCount(1);
});

test('shows an error banner while Docker is unreachable', async ({ page, backend }) => {
  const banner = page.locator('#error-banner');
  await expect(banner).toBeHidden();
  backend.error = 'Docker is not reachable: connection refused';
  backend.pushStatus();
  await expect(banner).toHaveText('Docker is not reachable: connection refused');
  await expect(page.locator('#status-text')).toHaveText('Docker unreachable');
  backend.error = '';
  backend.pushStatus();
  await expect(banner).toBeHidden();
  await expect(page.locator('#status-text')).toHaveText('All services running');
});

test('shows a warning banner that leaves the actions alone', async ({ page, backend }) => {
  const banner = page.locator('#warning-banner');
  await expect(banner).toBeHidden();
  backend.warning = 'The ddev at /usr/local/bin/ddev was replaced after this page\'s server started.';
  backend.pushStatus();
  await expect(banner).toHaveText(backend.warning);
  await expect(page.locator('#error-banner')).toBeHidden();
  await expect(page.locator('#btn-start-all')).toBeEnabled();
  backend.warning = '';
  backend.pushStatus();
  await expect(banner).toBeHidden();
});

test('shows the empty state', async ({ page, backend }) => {
  backend.setProjects([]);
  await expect(page.locator('#project-empty')).toBeVisible();
});

test('says why the list is empty while Docker is unreachable', async ({ page, backend }) => {
  backend.error = 'Docker is not reachable: connection refused';
  backend.setProjects([]);
  await expect(page.locator('#error-banner')).toBeVisible();
  await expect(page.locator('#project-empty')).toHaveText('Projects show once Docker is reachable.');
  backend.error = '';
  backend.pushStatus();
  await expect(page.locator('#project-empty')).toHaveText('No projects yet. Use “Add” to configure one.');
});

test('lists registered projects while Docker is unreachable', async ({ page, backend }) => {
  const unknown = (p) => ({ name: p.name, status: 'unknown', type: p.type, approot: p.approot });
  backend.error = 'Docker is not reachable: connection refused';
  backend.setProjects([unknown(running), unknown(stopped)]);
  const items = page.locator('#project-list li');
  await expect(items).toHaveCount(2);
  await expect(items.nth(1)).toContainText('unknown');
  await expect(items.nth(1).locator('.dot')).not.toHaveClass(/bad/);
  await expect(page.locator('#project-empty')).toBeHidden();
  await expect(page.locator('#status-chips')).toBeHidden();
  await expect(items.nth(1).getByRole('button', { name: 'Start wp' })).toHaveCount(0);
  await items.nth(1).click();
  // Opening the folder needs no Docker; starting the project does.
  await expect(page.locator('#detail .toolbar').getByRole('button', { name: 'Start', exact: true })).toBeDisabled();
  await expect(page.getByRole('button', { name: 'Open folder' })).toBeEnabled();
  backend.error = '';
  backend.setProjects([running, stopped]);
  await expect(page.locator('#detail .toolbar').getByRole('button', { name: 'Start', exact: true })).toBeEnabled();
  await expect(items.nth(1).getByRole('button', { name: 'Start wp' })).toHaveCount(1);
});

test('shows the start page until Docker brings back the selected project', async ({ page, backend }) => {
  backend.error = 'Docker is not reachable: connection refused';
  backend.setProjects([]);
  await expect(page.locator('#detail .home')).toBeVisible();
  await expect(page.locator('.news')).toContainText('DDEV v1.25.6 is out');
  // The list says why it is empty, and the actions that need Docker wait.
  await expect(page.locator('#project-empty')).toHaveText('Projects show once Docker is reachable.');
  await expect(page.locator('#status-chips')).toBeHidden();
  for (const name of ['Start all', 'Stop all', 'Power off']) await expect(page.getByRole('button', { name })).toBeDisabled();
  backend.error = '';
  backend.setProjects([running, stopped]);
  await expect(page.locator('#detail h1')).toContainText('d11');
  await expect(page.getByRole('button', { name: 'Start all' })).toBeEnabled();
});

test('says when the filter or a chip leaves no project', async ({ page }) => {
  await page.locator('#filter').fill('zzz');
  await expect(page.locator('#project-empty')).toHaveText('No project matches “zzz”.');
  await page.locator('#filter').fill('');
  await expect(page.locator('#project-empty')).toBeHidden();
  await page.getByRole('button', { name: /^Running/ }).click();
  await expect(page.locator('#project-list li')).toHaveCount(1);
  await expect(page.locator('#project-empty')).toBeHidden();
});

test('shows a detail error', async ({ page, backend }) => {
  delete backend.details.wp;
  await page.locator('#project-list li', { hasText: 'wp' }).click();
  await expect(page.locator('#detail')).toContainText('no project named wp');
});

test('renders names and output as text, not HTML', async ({ page, backend }) => {
  const name = '<img src=x onerror="window.pwned=1">';
  const p = { ...stopped, name, approot: '/tmp/x' };
  backend.details[name] = detail(p);
  backend.setProjects([p]);
  await page.locator('#project-list li', { hasText: name }).click();
  await expect(page.locator('.detail-head h1')).toContainText(name);
  const job = backend.addJob(name, name);
  backend.jobLines(job.id, ['<script>window.pwned=1</script>']);
  await page.locator('#activity-toggle').click();
  await page.locator('#job-list li').first().click();
  await expect(page.locator('#job-output')).toContainText('<script>window.pwned=1</script>');
  await expect(page.locator('#detail img, #job-output script, #project-list img')).toHaveCount(0);
  expect(await page.evaluate(() => window.pwned)).toBeUndefined();
});

test('fits a phone screen', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await expect(page.locator('.detail-head h1')).toContainText('d11');
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow).toBeLessThanOrEqual(0);
});

test('chips show running or stopped projects, with counts', async ({ page }) => {
  const items = page.locator('#project-list li');
  const chips = page.locator('#status-chips');
  await expect(chips.getByRole('button', { name: 'All 2' })).toHaveAttribute('aria-pressed', 'true');
  await chips.getByRole('button', { name: 'Running 1' }).click();
  await expect(items).toHaveCount(1);
  await expect(items).toContainText('d11');
  await chips.getByRole('button', { name: 'Stopped 1' }).click();
  await expect(items).toHaveCount(1);
  await expect(items).toContainText('wp');
  // The detail follows to a listed project.
  await expect(page.locator('.detail-head h1')).toContainText('wp');
  await expect(chips.getByRole('button', { name: 'Stopped 1' })).toHaveAttribute('aria-pressed', 'true');
  // The choice is kept for the next visit. The fixture clears storage on
  // every load, so read it instead of reloading.
  expect(await page.evaluate(() => localStorage.getItem('ddev.show'))).toBe('down');
  await chips.getByRole('button', { name: 'All 2' }).click();
  await expect(items).toHaveCount(2);
});

test('a #project= link selects that project', async ({ page }) => {
  await expect(page.locator('.detail-head h1')).toContainText('d11');
  await page.locator('#status-chips').getByRole('button', { name: 'Running 1' }).click();
  await page.evaluate(() => { location.hash = 'project=wp'; });
  await expect(page.locator('.detail-head h1')).toContainText('wp');
  await expect(page.locator('#project-list li', { hasText: 'wp' })).toHaveClass(/selected/);
  await expect(page.locator('#status-chips').getByRole('button', { name: 'All 2' })).toHaveAttribute('aria-pressed', 'true');
  // The hash follows the project shown, so the same link works again later.
  expect(await page.evaluate(() => location.hash)).toBe('#project=wp');
  await page.locator('#project-list li', { hasText: 'd11' }).click();
  await expect(page.locator('.detail-head h1')).toContainText('d11');
  expect(await page.evaluate(() => location.hash)).toBe('#project=d11');
  await page.evaluate(() => { location.hash = 'project=wp'; });
  await expect(page.locator('.detail-head h1')).toContainText('wp');
});

test('the smallest app window keeps the sidebar beside the project', async ({ page }) => {
  await page.setViewportSize({ width: 720, height: 480 });
  const side = await page.locator('.sidebar').boundingBox();
  const detail = await page.locator('#detail').boundingBox();
  expect(side.x + side.width).toBeLessThanOrEqual(detail.x + 1);
  await expect(page.locator('#project-list li', { hasText: 'wp' })).toBeInViewport();
  // An open Activity panel, its head included, leaves most of the height to
  // the page, and the chips above it.
  await page.locator('#activity-toggle').click();
  const activity = await page.locator('#activity').boundingBox();
  expect(activity.height).toBeLessThanOrEqual(480 * 0.35 + 1);
  const chips = await page.locator('#status-chips').boundingBox();
  expect(chips.y + chips.height).toBeLessThanOrEqual(activity.y);
});

test('a chip keeps its label and count on one line', async ({ page }) => {
  for (const [width, height] of [[800, 600], [720, 480]]) {
    await page.setViewportSize({ width, height });
    const heights = await page.locator('#status-chips .chip').evaluateAll((els) => els.map((e) => e.getBoundingClientRect().height));
    expect(Math.max(...heights), `chip heights at ${width}x${height}: ${heights}`).toBeLessThan(28);
  }
});

test('a narrow browser window stacks the sidebar above the project', async ({ page }) => {
  await page.setViewportSize({ width: 480, height: 700 });
  const side = await page.locator('.sidebar').boundingBox();
  const head = await page.locator('#detail .detail-head').boundingBox();
  expect(side.y + side.height).toBeLessThanOrEqual(head.y + 1);
  // The list scrolls with the sidebar, so its last project can be reached.
  const wp = page.locator('#project-list li', { hasText: 'wp' });
  await wp.scrollIntoViewIfNeeded();
  await wp.click();
  await expect(page.locator('#detail h1')).toContainText('wp');
});
