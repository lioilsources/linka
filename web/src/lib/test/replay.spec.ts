import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { parseCassette } from '../events';
import { ReplaySource, buildSpans } from '../source/replay';
import type { EventSink, SourceStatus } from '../source/types';
import { initialCore, reduceAll, type CoreState } from '../state/reducer';
import type { Envelope } from '../types';

const text = readFileSync(join(__dirname, '..', '..', '..', 'static', 'dev', 'cassette-dev.jsonl'), 'utf8');

function harness(opts: { autoplay?: boolean; speed?: number } = {}) {
	let t = 0;
	const sink = {
		core: initialCore() as CoreState,
		status: {} as SourceStatus,
		resets: 0,
		reset(run: number) {
			this.core = initialCore(run, 'replay');
			this.resets++;
		},
		apply(evs: Envelope[]) {
			this.core = reduceAll(this.core, evs);
		},
		statusFn(s: SourceStatus) {
			this.status = { ...this.status, ...s };
		}
	};
	const src = new ReplaySource(parseCassette(text), { now: () => t, autoTick: false, ...opts });
	const s: EventSink = { reset: (r) => sink.reset(r), apply: (e) => sink.apply(e), status: (x) => sink.statusFn(x) };
	src.start(s);
	const advance = (ms: number, step = 50) => {
		for (let k = 0; k < ms; k += step) {
			t += step;
			src.tick();
		}
	};
	return { src, sink, advance };
}

describe('ReplaySource', () => {
	it('splits the cassette into nine beats with monotonic due times', () => {
		const spans = buildSpans(parseCassette(text).events);
		expect(spans.map((s) => s.beat?.id)).toEqual(['B0', 'B1', 'B2', 'B3', 'B4', 'B5', 'B6', 'B7', 'B8']);
		for (const s of spans) for (let i = 1; i < s.due.length; i++) expect(s.due[i]).toBeGreaterThanOrEqual(s.due[i - 1]);
	});

	it('plays a beat in time and waits for the presenter at its end', () => {
		const { sink, advance } = harness();
		expect(sink.core.beat?.id).toBe('B0');
		const n0 = sink.core.completed.length;
		advance(10_000);
		const n1 = sink.core.completed.length;
		expect(n1).toBeGreaterThan(n0);
		advance(30_000);
		expect(sink.status.waiting).toBe('next');
		expect(sink.core.beat?.id).toBe('B0');
	});

	it('jump to a beat fast-forwards state without delays', () => {
		const { src, sink } = harness();
		src.goto(src.indexOfBeat('B6'));
		expect(sink.core.beat?.id).toBe('B6');
		expect(sink.core.calls['c-00431'].hints).toHaveLength(1);
		expect(sink.core.runbooks['RB-1']).toBeDefined();
	});

	it('the approval gate holds playback until approve()', () => {
		const { src, sink, advance } = harness();
		src.goto(src.indexOfBeat('B6'));
		advance(40_000, 100);
		expect(sink.status.waiting).toBe('approval');
		expect(sink.core.runbooks['RB-1'].approved).toBeNull();
		src.approve();
		advance(40_000, 100);
		expect(sink.core.runbooks['RB-1'].approved?.by).toBe('publikum');
		expect(sink.status.waiting).toBe('next');
	});

	it('autoplay at 20x runs the whole story', () => {
		const { sink, advance } = harness({ autoplay: true, speed: 20 });
		advance(60_000, 20);
		expect(sink.core.beat?.id).toBe('B8');
		expect(sink.core.runbooks['RB-1'].approved).not.toBeNull();
		expect(sink.core.incidents).toHaveLength(1);
	});

	it('prev() rebuilds earlier state', () => {
		const { src, sink } = harness();
		src.goto(src.indexOfBeat('B5'), Infinity);
		expect(sink.core.calls['c-00431']).toBeDefined();
		src.prev();
		expect(sink.core.calls['c-00431']).toBeUndefined();
		expect(sink.core.beat?.id).toBe('B4');
	});
});
