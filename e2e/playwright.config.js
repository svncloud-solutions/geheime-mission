// Browsertests gegen die echte Binary. Jeder Worker startet einen eigenen Server.
const { defineConfig } = require('@playwright/test');

module.exports = defineConfig({
  testDir: '.',
  testIgnore: 'cluster/**',
  timeout: 60_000,
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: 0,
  reporter: process.env.CI ? [['list'], ['github']] : [['list']],
  use: { hasTouch: true, isMobile: true, locale: 'de-DE', timezoneId: 'Europe/Berlin', viewport: { width: 390, height: 844 } },
});
