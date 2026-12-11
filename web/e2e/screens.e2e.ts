import { test } from '@playwright/test';

// Review screenshots of every view at projector sizes: npm run screens → screenshots/.
const SHOTS: { name: string; q: string; view?: number; click?: string }[] = [
	{ name: '1-hovor-h1', q: 'beat=B1&at=95000' },
	{ name: '1-hovor-h2-hint', q: 'beat=B5&at=40000' },
	{ name: '1-hovor-h1-konec', q: 'beat=B1&at=end' },
	{ name: '2-zeptej-se', q: 'beat=B2&at=end', click: 'Co nakonec problém vyřešilo?' },
	{ name: '3-zhodnoceni', q: 'beat=B3&at=end' },
	{ name: '4-flow', q: 'beat=B6&at=end', view: 4, click: 'Zeptat se obou' },
	{ name: '5-velky-obraz-b6', q: 'beat=B6&at=end' },
	{ name: '5-velky-obraz-b8', q: 'beat=B8&at=end' },
	{ name: '5-velky-obraz-b0', q: 'beat=B0&at=end' }
];

for (const size of [
	{ w: 1920, h: 1080 },
	{ w: 1280, h: 720 }
]) {
	for (const s of SHOTS) {
		test(`${s.name} ${size.w}`, async ({ page }) => {
			test.skip(!process.env.SCREENS, 'set SCREENS=1');
			await page.setViewportSize({ width: size.w, height: size.h });
			const view = s.view ? `&view=${s.view}` : '';
			await page.goto(`/?mode=replay&cassette=/dev/cassette-dev.jsonl&${s.q}${view}`);
			await page.waitForTimeout(800);
			if (s.click) {
				await page.getByRole('button', { name: s.click }).first().click();
				await page.waitForTimeout(4500);
			}
			await page.waitForTimeout(700);
			await page.screenshot({ path: `screenshots/${size.w}x${size.h}/${s.name}.png` });
		});
	}
}
