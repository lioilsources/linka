import { describe, expect, it } from 'vitest';
import { czkPerCall, fmtAge, fmtClock, hintSourceLine, stepForBeat, topicShares, volumeSeries } from '../state/selectors';
import type { AppStateJson, HintData } from '../types';

describe('selectors', () => {
	it('maps beats to story steps', () => {
		expect(stepForBeat({ id: 'B1', call: 'c' })).toBe(1);
		expect(stepForBeat({ id: 'B3' })).toBe(3);
		expect(stepForBeat({ id: 'B6' })).toBe(5);
		expect(stepForBeat(null)).toBe(5);
	});

	it('formats clock and age', () => {
		expect(fmtClock(50700)).toBe('14:05:00');
		expect(fmtAge(132)).toBe('před 2 min');
	});

	it('hint source line follows the plan copy', () => {
		const h: HintData = { hint_id: 'h', solution_id: 'sol-c-00412', source: 'call', verified: false, title: '', steps: [], source_call: 'c-00412', agent_name: 'Jana K.', age_s: 132, score: 0.8 };
		expect(hintSourceLine(h)).toBe('Vyřešila Jana K. před 2 min · neověřeno');
		expect(hintSourceLine({ ...h, agent_name: 'Petr N.' })).toBe('Vyřešil Petr N. před 2 min · neověřeno');
		expect(hintSourceLine({ ...h, source: 'runbook', solution_id: 'sol-RB-1', verified: true })).toBe('Runbook RB-1 · schváleno');
	});

	it('Kč per call needs both price and bench, no defaults', () => {
		const st = { config: { gpu_price_czk_per_hour: 55 }, measured: { bench: null } } as unknown as AppStateJson;
		expect(czkPerCall(st)).toBeNull();
		st.measured.bench = { calls_per_hour: 400 };
		expect(czkPerCall(st)).toBeCloseTo(0.1375);
		st.measured.bench = { calls_per_hour: 400, calls_per_hour_with_asr: 200 };
		expect(czkPerCall(st)).toBeCloseTo(0.275);
		st.config.gpu_price_czk_per_hour = null;
		expect(czkPerCall(st)).toBeNull();
	});

	it('buckets volume and topic shares', () => {
		const base = { bucket_s: 300, buckets: [{ st: 0, p10: 1, p50: 2, p90: 3 }, { st: 300, p10: 1, p50: 2, p90: 3 }], topic_share: { a: 0.5, b: 0.5 }, aht_s: {} };
		const rows = [
			{ id: '1', st_end: 10, topic: 'a' },
			{ id: '2', st_end: 20, topic: 'a' },
			{ id: '3', st_end: 310, topic: 'b' }
		] as never[];
		const v = volumeSeries(rows, base, 300);
		expect(v[0].count).toBe(2);
		expect(Number.isNaN(v[1].count)).toBe(true);
		const t = topicShares(rows, base, 400, 1000);
		expect(t[0]).toMatchObject({ topic: 'a', now: 2 / 3, normal: 0.5 });
	});
});
