// Eine Runde zu zweit gegen einen laufenden Server. Dazwischen tauscht deploy/kind-test.sh den Pod aus.
const { test, expect } = require('@playwright/test');
const path = require('node:path');
const { claim, createGame } = require('../server');

const url = process.env.BASE_URL;
const file = n => path.join(process.env.STATE, `${n}.json`);

test('erste Hälfte: erstellen, einladen, starten', async ({ browser }) => {
  const phones = [];
  for (let i = 0; i < 2; i++) phones.push(await (await browser.newContext()).newPage());
  const [a, b] = phones;
  const game = await createGame({ url }, a, { names: ['Anna', 'Ben'], theme: 'festival' });
  await b.goto(game);
  await claim(a, 'Anna');
  await claim(b, 'Ben');
  await a.locator('#start').tap();
  // Auflösung zur übernächsten vollen Minute, in deutscher Zeit
  const at = new Date(Date.now() + 90_000).toLocaleString('sv-SE', { timeZone: 'Europe/Berlin' }).slice(0, 16).replace(' ', 'T');
  await a.locator('#start-at').fill(at);
  await a.locator('#start-form .go').tap();
  await expect(b.locator('body')).toHaveAttribute('data-phase', 'running');
  for (const [i, p] of phones.entries()) await p.context().storageState({ path: file(i) });
  require('node:fs').writeFileSync(file('url'), JSON.stringify(game));
});

test('zweite Hälfte: neuer Pod, noch angemeldet, auflösen', async ({ browser }) => {
  const game = JSON.parse(require('node:fs').readFileSync(file('url')));
  const phones = [];
  for (let i = 0; i < 2; i++) phones.push(await (await browser.newContext({ storageState: file(i) })).newPage());
  for (const [i, p] of phones.entries()) {
    await p.goto(game);
    await expect(p.locator('body')).toHaveAttribute('data-me', String(i));
    await expect(p.locator('body')).toHaveAttribute('data-phase', 'reveal', { timeout: 100_000 });
    await p.locator('#end').tap();
  }
  for (let i = 0; i < 2; i++) await phones[i].locator('#places .place').nth(i).locator('[data-flip]').tap();
  await phones[0].locator('[data-award]').first().locator('button').last().tap();
  for (const p of phones) {
    await expect(p.locator('#places li:visible')).toHaveCount(4);
    await expect(p.locator('.picks [aria-pressed=true]')).toHaveText(['Ben']);
  }
});
