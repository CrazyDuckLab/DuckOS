// @ts-check
const { test, expect } = require("@playwright/test");

// Exercise the real dashboard bundle without enrolling an owner or signing in.
for (const enrolled of [false, true]) {
  const screen = enrolled ? "Sign-in" : "Owner enrollment";
  test(`${screen} keeps language, theme and form controls within the viewport`, async ({
    page,
  }) => {
    await page.route("**/api/v1/auth/status", (route) =>
      route.fulfill({ json: { mode: "local-sessions", enrolled } }),
    );
    await page.goto("/");
    await expect(page.locator("#username")).toBeVisible();
    await expect(page.locator("#bootstrap")).toHaveCount(enrolled ? 0 : 1);
    const language = page.locator('select[name="language"]');
    const theme = page.locator('select[name="theme"]');
    const root = page.locator("html");
    for (const width of [375, 320, 580, 581, 768, 1440]) {
      await page.setViewportSize({ width, height: 812 });
      await expect(page.locator(".login-story")).toBeVisible({
        visible: width > 760,
      });
      const headings = new Set();
      for (const locale of ["en", "ru", "de", "es"]) {
        await language.selectOption(locale);
        await expect(root).toHaveAttribute("data-locale", locale);
        await expect(root).toHaveAttribute("lang", locale);
        const title = await page.locator("#identity-title").innerText();
        expect(title.trim().length).toBeGreaterThan(0);
        headings.add(title);
        if (locale === "ru") {
          expect(title).toMatch(/[А-Яа-яЁё]/);
          await expect(page.locator('label[for="password"]')).toHaveText(
            "Пароль",
          );
        }
        const overflow = await page.evaluate(
          () => document.documentElement.scrollWidth - window.innerWidth,
        );
        expect(
          overflow,
          `${screen} at ${width}px, ${locale}`,
        ).toBeLessThanOrEqual(0);
      }
      expect(headings.size).toBe(4);
      for (const select of [language, theme]) {
        await expect(select).toBeInViewport({ ratio: 1 });
        if (width <= 580) {
          const height = await select.evaluate(
            (el) => el.getBoundingClientRect().height,
          );
          expect(height).toBeGreaterThanOrEqual(44);
        }
      }
      await language.press("Tab");
      await expect(theme).toBeFocused();
      await theme.selectOption("light");
      await expect(root).toHaveAttribute("data-theme", "light");
      await theme.selectOption("dark");
      await expect(root).toHaveAttribute("data-theme", "dark");
      await theme.press("Tab");
      await expect(
        page.locator(enrolled ? "#username" : "#bootstrap"),
      ).toBeFocused();
    }
  });
}
