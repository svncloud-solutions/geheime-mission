const { defineConfig } = require('@playwright/test');

module.exports = defineConfig({
  testDir: './cluster',
  timeout: 150_000,
  workers: 1,
  reporter: [['list']],
  use: { hasTouch: true, isMobile: true, locale: 'de-DE', timezoneId: 'Europe/Berlin', viewport: { width: 390, height: 844 } },
});
