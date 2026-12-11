import type { Cassette } from '../events';
import type { AudioRef, CallStartedData, Envelope, SegmentData, StoryBeatData } from '../types';
import type { EventSink, EventSource, SourceStatus } from './types';

/** Audio that can drive the clock of a realtime beat (plan §8.4). */
export interface AudioClock {
	/** Start the call audio at `offsetS`. Resolves true when audio is actually playing. */
	start(audio: AudioRef, offsetS: number): Promise<boolean>;
	/** Seconds into the audio, or null when no audio is loaded. */
	position(): number | null;
	ended(): boolean;
	paused(): boolean;
	pause(): void;
	resume(): void;
	stop(): void;
}

export interface ReplayOptions {
	speed?: number;
	/** Advance beats automatically (tests, unattended loop). Also auto-approves gates. */
	autoplay?: boolean;
	clock?: AudioClock | null;
	now?: () => number;
	/** Set false in unit tests and call tick() by hand. */
	autoTick?: boolean;
	/** Event types that pause playback until the presenter acts (interactive replay). */
	gates?: string[];
}

interface BeatSpan {
	index: number;
	beat: StoryBeatData | null;
	from: number; // index into events (inclusive), the story.beat itself
	to: number; // exclusive
	startWall: number;
	callStartWall: number | null;
	due: number[]; // per event in span, ms from beat start
}

const DWELL_MS = 2500;

/**
 * ReplaySource: plays a cassette. Timing per beat from wall_ms; in realtime
 * beats the clock follows the call audio so pause and seek work. Jumping to a
 * beat fast-forwards through the reducer without delays.
 */
export class ReplaySource implements EventSource {
	readonly mode = 'replay' as const;
	readonly spans: BeatSpan[];
	private sink: EventSink | null = null;
	private timer: ReturnType<typeof setInterval> | null = null;
	private now: () => number;

	private beatIdx = 0;
	private cursor = 0; // next event index within current span (relative)
	private t0 = 0; // wall time (now()) when beat time was 0, for wall clock mode
	private pausedAt: number | null = null;
	private audioDriving = false;
	private audioEndBeatMs: number | null = null;
	private audioEndedAt = 0;
	private lastBeatMs = 0;
	private gateOpen = false;
	private waiting: SourceStatus['waiting'] = null;
	private doneAt: number | null = null;
	speed: number;
	autoplay: boolean;
	private clock: AudioClock | null;
	private gates: string[];

	constructor(
		readonly cassette: Cassette,
		opts: ReplayOptions = {}
	) {
		this.speed = opts.speed ?? 1;
		this.autoplay = opts.autoplay ?? false;
		this.clock = opts.clock ?? null;
		this.now = opts.now ?? (() => performance.now());
		this.gates = opts.gates ?? ['runbook.approved'];
		this.spans = buildSpans(cassette.events);
		this.autoTickEnabled = opts.autoTick ?? true;
	}
	private autoTickEnabled: boolean;

	get beatCount() {
		return this.spans.length;
	}
	get currentBeat() {
		return this.beatIdx;
	}
	get run() {
		return this.cassette.header.run;
	}

	start(sink: EventSink): void {
		this.sink = sink;
		if (this.autoTickEnabled && !this.timer) this.timer = setInterval(() => this.tick(), 40);
		this.goto(0);
	}

	stop(): void {
		if (this.timer) clearInterval(this.timer);
		this.timer = null;
		this.clock?.stop();
		this.sink = null;
	}

	/** Index of span for a beat id like "B5". */
	indexOfBeat(id: string): number {
		return this.spans.findIndex((s) => s.beat?.id === id);
	}

	/** Jump to beat `i`, positioned `atMs` into it (Infinity = end of beat). */
	goto(i: number, atMs = 0): void {
		if (!this.sink) return;
		i = Math.max(0, Math.min(this.spans.length - 1, i));
		this.clock?.stop();
		this.audioDriving = false;
		this.audioEndBeatMs = null;
		this.beatIdx = i;
		this.waiting = null;
		this.gateOpen = false;
		this.doneAt = null;
		this.pausedAt = null;
		this.rebuild(atMs);
		const span = this.spans[i];
		const startAt = Number.isFinite(atMs) ? atMs : (span.due[span.due.length - 1] ?? 0);
		this.t0 = this.now() - startAt / this.speed;
		this.lastBeatMs = startAt;
		// If the jump lands inside a realtime call, start its audio at the right offset.
		if (span.beat?.kind === 'realtime' && Number.isFinite(atMs)) {
			const k = this.cassette.events.slice(span.from, span.to).findIndex((x) => x.type === 'call.started');
			if (k >= 0 && k < this.cursor) this.startAudioAt(span, startAt);
		}
		this.emitStatus();
		if (Number.isFinite(atMs)) this.tick();
		else this.finishBeat();
	}

	next(): void {
		if (this.beatIdx >= this.spans.length - 1) {
			// Last beat: just flush it.
			this.flushRest();
			return;
		}
		this.flushRest();
		this.goto(this.beatIdx + 1);
	}

	prev(): void {
		this.goto(this.beatIdx - 1);
	}

	/** Release an approval gate (Schválit in replay). */
	approve(): void {
		if (this.waiting === 'approval') {
			this.gateOpen = true;
			this.waiting = null;
			this.tick();
		}
	}

	pause(): void {
		if (this.pausedAt !== null) return;
		this.pausedAt = this.now();
		if (this.audioDriving) this.clock?.pause();
		this.emitStatus();
	}

	resume(): void {
		if (this.pausedAt === null) return;
		this.t0 += this.now() - this.pausedAt;
		if (this.audioEndBeatMs !== null) this.audioEndedAt += this.now() - this.pausedAt;
		this.pausedAt = null;
		if (this.audioDriving) this.clock?.resume();
		this.emitStatus();
	}

	setSpeed(x: number): void {
		const ms = this.beatMs();
		this.speed = x;
		this.t0 = this.now() - ms / x;
	}

	/** Current time in the beat, ms. */
	beatMs(): number {
		const span = this.spans[this.beatIdx];
		const now = this.pausedAt ?? this.now();
		if (this.audioDriving && this.clock && span?.callStartWall != null) {
			if (this.audioEndBeatMs !== null) return this.audioEndBeatMs + (now - this.audioEndedAt) * this.speed;
			const at = this.clock.position();
			if (at != null) {
				const ms = span.callStartWall - span.startWall + at * 1000;
				if (this.clock.ended()) {
					this.audioEndBeatMs = ms;
					this.audioEndedAt = now;
				}
				return ms;
			}
		}
		return (now - this.t0) * this.speed;
	}

	/** Advance playback; called by the timer (or by tests). */
	tick(): void {
		if (!this.sink) return;
		const span = this.spans[this.beatIdx];
		if (!span) return;
		const ms = this.beatMs();
		// Audio seeked backwards: rebuild state at the new position.
		if (this.audioDriving && ms < this.lastBeatMs - 400) {
			this.rebuild(ms);
			this.lastBeatMs = ms;
			this.emitStatus();
			return;
		}
		this.lastBeatMs = ms;
		if (this.pausedAt !== null) return;
		const n = span.to - span.from;
		const out: Envelope[] = [];
		while (this.cursor < n) {
			const e = this.cassette.events[span.from + this.cursor];
			if (span.due[this.cursor] > ms) break;
			if (this.gates.includes(e.type) && !this.gateOpen && !this.autoplay) {
				if (this.waiting !== 'approval') {
					this.waiting = 'approval';
					this.flush(out);
					this.emitStatus();
				}
				return;
			}
			if (this.gates.includes(e.type)) this.gateOpen = false;
			out.push(e);
			this.cursor++;
			if (e.type === 'call.started') this.onCallStarted(span, e as Envelope<CallStartedData>);
		}
		this.flush(out);
		if (this.cursor >= n) this.finishBeat();
	}

	private flush(out: Envelope[]) {
		if (out.length) this.sink?.apply(out.splice(0));
	}

	private finishBeat() {
		const now = this.now();
		if (this.doneAt === null) {
			this.doneAt = now;
			if (!this.autoplay) {
				this.waiting = this.beatIdx < this.spans.length - 1 ? 'next' : null;
			}
			this.emitStatus();
		}
		if (this.autoplay && this.pausedAt === null && this.beatIdx < this.spans.length - 1) {
			if ((now - this.doneAt) * this.speed >= DWELL_MS) this.goto(this.beatIdx + 1);
		}
	}

	private flushRest() {
		const span = this.spans[this.beatIdx];
		if (!span || !this.sink) return;
		const rest = this.cassette.events.slice(span.from + this.cursor, span.to);
		this.cursor = span.to - span.from;
		this.clock?.stop();
		this.audioDriving = false;
		if (rest.length) this.sink.apply(rest);
	}

	/** Reset the sink and apply everything before the current beat plus its events due by `atMs`. */
	private rebuild(atMs: number) {
		const sink = this.sink!;
		const span = this.spans[this.beatIdx];
		sink.reset(this.run, 'replay');
		const before = this.cassette.events.slice(0, span.from);
		let c = 0;
		const n = span.to - span.from;
		while (c < n && span.due[c] <= atMs) c++;
		const within = this.cassette.events.slice(span.from, span.from + c);
		this.cursor = c;
		sink.apply([...before, ...within]);
	}

	private onCallStarted(span: BeatSpan, e: Envelope<CallStartedData>) {
		if (span.beat?.kind !== 'realtime' || !e.data.audio || !this.clock) return;
		this.startAudioAt(span, span.due[this.cursor - 1] ?? 0, e.data.audio);
	}

	private startAudioAt(span: BeatSpan, beatMs: number, audio?: AudioRef) {
		if (!this.clock || span.callStartWall == null || this.speed !== 1) return;
		if (!audio) {
			const started = this.cassette.events
				.slice(span.from, span.to)
				.find((x) => x.type === 'call.started') as Envelope<CallStartedData> | undefined;
			audio = started?.data.audio ?? undefined;
		}
		if (!audio) return;
		const offsetS = Math.max(0, (beatMs - (span.callStartWall - span.startWall)) / 1000);
		const beatAtStart = this.beatIdx;
		void this.clock.start(audio, offsetS).then((ok) => {
			if (this.beatIdx !== beatAtStart) return;
			if (ok) {
				this.audioDriving = true;
				this.audioEndBeatMs = null;
			}
			// When audio is blocked, the wall clock keeps running: nothing to do.
		});
	}

	private emitStatus() {
		this.sink?.status?.({
			connected: true,
			beatIndex: this.beatIdx,
			beatCount: this.spans.length,
			playing: this.pausedAt === null,
			waiting: this.waiting,
			ended: this.beatIdx === this.spans.length - 1 && this.doneAt !== null
		});
	}
}

/** Split events into beat spans and compute per-event due times (ms from beat start). */
export function buildSpans(events: Envelope[]): BeatSpan[] {
	const spans: BeatSpan[] = [];
	let cur: BeatSpan | null = null;
	const close = (to: number) => {
		if (cur) {
			cur.to = to;
			spans.push(cur);
		}
	};
	events.forEach((e, i) => {
		if (e.type === 'story.beat' || cur === null) {
			close(i);
			const isBeat = e.type === 'story.beat';
			cur = {
				index: spans.length,
				beat: isBeat ? (e.data as StoryBeatData) : null,
				from: i,
				to: i,
				startWall: e.wall_ms ?? 0,
				callStartWall: null,
				due: []
			};
		}
	});
	close(events.length);
	// Merge a leading non-beat prelude into the first beat.
	if (spans.length > 1 && spans[0].beat === null) {
		const pre = spans.shift()!;
		spans[0].from = pre.from;
		spans[0].startWall = pre.startWall;
		spans.forEach((s, k) => (s.index = k));
	}
	for (const s of spans) {
		const evs = events.slice(s.from, s.to);
		const started = evs.find((e) => e.type === 'call.started');
		s.callStartWall = started?.wall_ms ?? null;
		const realtime = s.beat?.kind === 'realtime' && s.callStartWall != null;
		s.due = evs.map((e) => {
			const wallRel = (e.wall_ms ?? s.startWall) - s.startWall;
			if (realtime && e.type === 'transcript.segment' && e.call === started?.call) {
				const d = e.data as SegmentData;
				return s.callStartWall! - s.startWall + d.t1 * 1000 + (d.asr_ms ?? 0);
			}
			return wallRel;
		});
		// Keep due times monotonic so causal order holds.
		for (let k = 1; k < s.due.length; k++) s.due[k] = Math.max(s.due[k], s.due[k - 1]);
	}
	return spans;
}
