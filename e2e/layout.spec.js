const { test, expect, createGame, claim, start } = require('./server');

const all = ['Anna', 'Maximiliane-Alexandrineee', 'WWWWWWWWWWWWWWWWWWWWWWWW', 'Ben', 'Karl-Heinz von der Aue', 'Ö', 'Friederike', '👩‍🚀 Zoë', 'Cem', 'Bartholomäus', 'Dana', 'Donaudampfschifffahrtska']
  .map(n => [...n].slice(0, 24).join(''));

// Kein waagerechtes Scrollen, große Tippflächen, nichts ragt heraus.
async function check(page, where) {
  const bad = await page.evaluate(() => {
    const out = [];
    const width = document.documentElement.clientWidth;
    const root = document.querySelector('.sheet:not([hidden])') || document.body;
    for (const el of [document.scrollingElement, root]) if (el.scrollWidth > width) out.push(`scrollt waagerecht: ${el.scrollWidth} > ${width}`);
    window.scrollTo(50, window.scrollY);
    if (window.scrollX) out.push('lässt sich waagerecht verschieben');
    for (const el of root.querySelectorAll('button, a, input, summary, label.switch, label.theme')) {
      if (!el.checkVisibility({ opacityProperty: true }) || el.closest('[inert]')) continue;
      const r = el.getBoundingClientRect();
      const name = `${el.tagName} ${el.id || el.textContent.trim().slice(0, 30)}`;
      if (r.left < -0.5 || r.right > width + 0.5) out.push(`ragt heraus: ${name}`);
      if (r.height < 47.5 && !el.closest('label')) out.push(`zu niedrig (${r.height}): ${name}`);
      if (el.matches('.field') && parseFloat(getComputedStyle(el).fontSize) < 16) out.push(`Schrift unter 16 px: ${name}`);
      if (el.matches('.player')) {
        const box = el.querySelector('.tile').getBoundingClientRect();
        for (const t of el.querySelectorAll('b, small')) {
          const b = t.getBoundingClientRect();
          if (b.top < box.top - 8 || b.bottom > r.bottom || t.scrollWidth > t.clientWidth + 1 && t.clientWidth) out.push(`Text passt nicht: ${name}`);
        }
      }
    }
    return [...new Set(out)];
  });
  expect(bad, where).toEqual([]);
}

async function inThumbZone(page, selector) {
  await expect(page.locator(selector)).toBeVisible();
  const box = await page.locator(selector).boundingBox();
  const { height } = page.viewportSize();
  expect(box.y).toBeGreaterThan(height / 2);
  expect(box.y + box.height).toBeLessThanOrEqual(height);
}

for (const width of [320, 390, 430]) {
  for (const n of [2, 4, 6, 8, 10, 12]) {
    test(`${width} px, ${n} Personen`, async ({ server, phone }) => {
      const size = { viewport: { width, height: width === 320 ? 568 : 844 }, reducedMotion: 'reduce' };
      const [a, b] = [await phone(size), await phone(size)];
      const names = all.slice(0, n);
      const url = await createGame(server, a, { names, theme: n % 4 ? 'silvester' : 'party' });
      await check(a, 'nach dem Erstellen');
      await a.locator('.player').last().tap();
      await check(a, 'Rückfrage');
      await a.locator('#s-confirm [data-close]').tap();
      await claim(a, names[0]);
      await b.goto(url);
      await check(b, 'eingeladen');
      await b.locator('.player').first().tap();
      await check(b, 'Anmeldung');
      await b.locator('#s-login [data-close]').tap();
      await claim(b, names[1]);
      await expect(a.locator('#start')).toBeEnabled();
      await a.evaluate(() => window.scrollTo(0, 0));
      await inThumbZone(a, '#start');
      await check(a, 'Lobby');
      await a.locator('#start').tap();
      await check(a, 'Start');
      await a.locator('#start-form [data-close]').tap();
      await start(a);
      await check(a, 'Spiel');
      await a.evaluate(() => window.scrollTo(0, 0));
      await inThumbZone(a, '.if-running .go');
      await a.locator('.if-running .go').tap();
      await expect(a.locator('#s-card')).toBeVisible();
      await check(a, 'Karte');
      await inThumbZone(a, '#s-card .go');
      await a.locator('#s-card .go').tap();
      await server.restartAtReveal(url.split('/').pop());
      await a.reload();
      await a.locator('#end').tap();
      for (let i = 0; i < n; i++) {
        await a.locator('#places .place').nth(i).locator('[data-flip]').tap();
        await expect(a.locator('#places li:visible')).toHaveCount(2 * (i + 1));
      }
      await a.locator('[data-award]').last().locator('button').last().tap();
      await expect(a.locator('.picks [aria-pressed=true]')).toHaveCount(1);
      await check(a, 'Auflösung');
      await a.locator('#s-end [data-close]').tap();
      await a.goto(`${url}/karte`);
      await check(a, 'Spielkarte');
    });
  }

  test(`${width} px, Formular`, async ({ server, phone }) => {
    const p = await phone({ viewport: { width, height: 640 } });
    await p.goto(server.url);
    await check(p, 'Formular');
    await inThumbZone(p, '#create');
    await p.locator('#names-box summary').tap();
    await p.locator('#names input').first().fill('Anna');
    await p.keyboard.press('Enter');
    await expect(p.locator('#names input').nth(1)).toBeFocused();
    while (await p.locator('#add').isVisible()) await p.locator('#add').tap();
    await expect(p.locator('#names input')).toHaveCount(12);
    await check(p, 'Formular mit 12 Zeilen');
    await p.locator('.remove').nth(5).tap();
    await expect(p.locator('#names input')).toHaveCount(11);
  });
}

test('breiter Bildschirm zeigt dieselbe Spalte', async ({ server, phone }) => {
  const p = await phone({ viewport: { width: 1280, height: 800 }, isMobile: false });
  await createGame(server, p);
  const box = await p.locator('#home').boundingBox();
  expect(box.width).toBe(480);
  expect(Math.round(box.x)).toBe(400);
});

test('Kontrast und Spielkarte in jedem Thema', async ({ server, phone }) => {
  const p = await phone();
  await p.goto(server.url);
  const themes = await p.locator('[name=thema]').evaluateAll(els => els.map(e => e.value));
  expect(themes).toHaveLength(7);
  for (const theme of themes) {
    await p.goto(server.url);
    await p.locator(`.theme[data-theme=${theme}]`).tap();
    const weak = await p.evaluate(() => {
      const css = getComputedStyle(document.body);
      const lum = name => {
        const h = css.getPropertyValue(`--${name}`).trim();
        const c = [1, 3, 5].map(i => parseInt(h.slice(i, i + 2), 16) / 255).map(v => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
        return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2];
      };
      const ratio = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((m, n) => n - m); return (x + 0.05) / (y + 0.05); };
      return [['fg', 'sky'], ['cream', 'base'], ['cream', 'deep'], ['cream', 'coal'], ['cream', 'iron'], ['ink', 'accent'], ['accent', 'coal'], ['ink', 'cream']]
        .map(([a, b]) => [a, b, ratio(a, b)]).filter(x => x[2] < 4.5);
    });
    expect(weak, theme).toEqual([]);
    const url = await createGame(server, p, { theme });
    await p.goto(`${url}/karte`);
    await p.emulateMedia({ media: 'print' });
    const cut = await p.evaluate(() => {
      const bottom = document.querySelector('.paper').getBoundingClientRect().bottom;
      const boxes = [...document.querySelectorAll('.paper > *, .steps > li')].map(e => e.getBoundingClientRect());
      const steps = document.querySelector('.steps').getBoundingClientRect();
      const li = [...document.querySelectorAll('.steps > li')].map(e => e.getBoundingClientRect().bottom);
      return Math.max(...boxes.map(b => b.bottom)) > bottom + 1 || Math.max(...li) > steps.bottom + 1;
    });
    expect(cut, `abgeschnitten bei ${theme}`).toBe(false);
    await p.emulateMedia({ media: null });
    const pdf = await p.pdf({ preferCSSPageSize: true, printBackground: true });
    expect((pdf.toString('latin1').match(/\/Type\s*\/Page\b/g) || []).length, `Seiten bei ${theme}`).toBe(1);
  }
});
