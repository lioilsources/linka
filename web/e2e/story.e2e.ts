import { expect, test } from '@playwright/test';

// Plays the dev cassette at 20× (plan §8.4): hint in H2, approved runbook, incident card.
test('replay at 20x runs the story B0–B8', async ({ page }) => {
	const errors: string[] = [];
	page.on('pageerror', (e) => errors.push(e.message));
	await page.setViewportSize({ width: 1920, height: 1080 });
	await page.goto('/?mode=replay&cassette=/dev/cassette-dev.jsonl&speed=20&autoplay=1');
	await expect(page.getByTestId('mode-badge')).toHaveText(/ZÁZNAM/);

	// H2: the hint card from H1 appears in the operator's seat.
	const hint = page.getByTestId('hint-card');
	await expect(hint).toBeVisible({ timeout: 60_000 });
	await expect(hint).toContainText('Vyřešila Jana K.');
	await expect(hint).toContainText('neověřeno');
	await expect(hint).toContainText('Typ připojení');

	// B6: the big picture shows the incident and the runbook gets approved.
	await expect(page.getByTestId('incident-card')).toContainText('WX-300', { timeout: 60_000 });
	await expect(page.getByTestId('runbook-approved')).toBeVisible({ timeout: 60_000 });
	await expect(page.getByTestId('replay-status')).toHaveText(/Konec záznamu/, { timeout: 60_000 });
	await expect(page.getByTestId('czk-per-call')).toContainText('Kč');
	expect(errors).toEqual([]);
});

test('interactive replay waits for approval and the Schválit button releases it', async ({ page }) => {
	await page.setViewportSize({ width: 1280, height: 720 });
	await page.goto('/?mode=replay&cassette=/dev/cassette-dev.jsonl&speed=20&beat=B6');
	await expect(page.getByTestId('replay-status')).toHaveText(/Čeká na schválení/, { timeout: 30_000 });
	await page.getByTestId('approve').click();
	await expect(page.getByTestId('runbook-approved')).toBeVisible();
});

test('ask the call: chip streams a cached answer with segment refs', async ({ page }) => {
	await page.setViewportSize({ width: 1920, height: 1080 });
	await page.goto('/?mode=replay&cassette=/dev/cassette-dev.jsonl&speed=20&beat=B2&at=end');
	await page.getByRole('button', { name: 'Co nakonec problém vyřešilo?' }).click();
	await expect(page.locator('.answer .a')).toContainText('VDSL', { timeout: 10_000 });
	await expect(page.locator('.answer .ref').first()).toBeVisible();
	await expect(page.getByLabel('Vlastní otázka')).toBeDisabled();
});
