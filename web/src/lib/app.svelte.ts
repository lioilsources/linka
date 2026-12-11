import { BundleApi, HttpApi, type Api } from './api';
import { AudioDeck } from './audio.svelte';
import { parseCassette } from './events';
import { LiveSource } from './source/live';
import { ReplaySource } from './source/replay';
import type { EventSink, EventSource, SourceStatus } from './source/types';
import { initialCore, reduceAll, type CoreState } from './state/reducer';
import { stepForBeat, type StepId } from './state/selectors';
import type { AppStateJson, CallDetail, Envelope, Mode, Peaks } from './types';

export interface BootOptions {
	mode: Mode | null;
	cassette: string | null;
	bundle: string | null;
	speed: number;
	autoplay: boolean;
	jump: string | null;
	jumpAt: number | null;
	view: StepId | null;
}

export function readBootOptions(url: URL): BootOptions {
	const q = url.searchParams;
	const num = (k: string) => (q.has(k) && Number.isFinite(Number(q.get(k))) ? Number(q.get(k)) : null);
	const view = num('view');
	const at = q.get('at');
	return {
		mode: q.get('mode') === 'replay' ? 'replay' : q.get('mode') === 'live' ? 'live' : null,
		cassette: q.get('cassette'),
		bundle: q.get('bundle'),
		speed: num('speed') ?? 1,
		autoplay: q.get('autoplay') === '1',
		jump: q.get('beat'),
		jumpAt: at === 'end' ? Infinity : at != null ? Number(at) : null,
		view: view && view >= 1 && view <= 5 ? (view as StepId) : null
	};
}

function dirOf(url: string): string {
	const i = url.lastIndexOf('/');
	return i >= 0 ? url.slice(0, i + 1) : './';
}

/** Default location of the cassette for "Přepnout na záznam" from live (not in api.md, see docs/web.md). */
const LIVE_REPLAY_BUNDLE = '/replay/';

/** Application store: one per page. The UI is a pure function of `core` + `state`. */
export class App {
	mode = $state<Mode>('live');
	core = $state.raw<CoreState>(initialCore());
	state = $state.raw<AppStateJson | null>(null);
	status = $state<SourceStatus>({ connected: false });
	error = $state<string | null>(null);
	ready = $state(false);
	viewOverride = $state<StepId | null>(null);
	calls = $state.raw<Record<string, CallDetail>>({});
	peaks = $state.raw<Record<string, Peaks>>({});

	api: Api = new HttpApi();
	source = $state.raw<EventSource | null>(null);
	deck: AudioDeck;
	opts: BootOptions | null = null;
	private lastBeatId: string | null = null;
	private liveAudioCall: string | null = null;

	/** silent: never play call audio (director, /join). */
	constructor(readonly silent = false) {
		this.deck = new AudioDeck((p) => this.api.audioUrl(p));
	}

	get step(): StepId {
		return this.viewOverride ?? stepForBeat(this.core.beat);
	}

	get replay(): ReplaySource | null {
		return this.source instanceof ReplaySource ? this.source : null;
	}

	// ---- EventSink ----
	reset(run: number, mode: Mode): void {
		this.core = initialCore(run, mode);
	}

	apply(events: Envelope[]): void {
		const prevBeat = this.core.beat?.id ?? null;
		this.core = reduceAll(this.core, events);
		const beat = this.core.beat;
		if (beat && beat.id !== prevBeat && beat.id !== this.lastBeatId) {
			this.lastBeatId = beat.id;
			this.viewOverride = null;
		}
		if (this.mode === 'live' && !this.silent) this.liveSideEffects(events);
		for (const e of events) {
			if (e.type === 'call.ended' && e.call) void this.loadCall(e.call, this.mode === 'live');
			if (e.type === 'call.started' && e.call) {
				const d = e.data as { audio?: { peaks: string } | null };
				if (d.audio?.peaks) void this.loadPeaks(d.audio.peaks);
			}
		}
	}

	statusUpdate(s: SourceStatus) {
		this.status = { ...this.status, ...s };
	}

	// ---- boot ----
	async boot(url: URL) {
		const o = readBootOptions(url);
		this.opts = o;
		try {
			if (o.mode === 'replay' || o.cassette || o.bundle) {
				await this.startReplay(o.bundle ?? (o.cassette ? dirOf(o.cassette) : '/'), o.cassette, o);
			} else {
				try {
					await this.startLive();
				} catch (err) {
					// No live server: a static bundle next to the app?
					const probe = await fetch('cassette.jsonl', { method: 'HEAD' }).catch(() => null);
					if (o.mode !== 'live' && probe?.ok) await this.startReplay('/', null, o);
					else throw err;
				}
			}
			this.ready = true;
		} catch (err) {
			this.error = err instanceof Error ? err.message : String(err);
		}
	}

	private async startLive() {
		this.api = new HttpApi();
		const st = await this.api.getState();
		this.state = st;
		this.mode = 'live';
		this.core = initialCore(st.run, 'live');
		const src = new LiveSource();
		this.source = src;
		src.start(this.sinkProxy());
	}

	async startReplay(bundle: string, cassetteUrl: string | null, o: Partial<BootOptions> = {}, fromBeat?: string | null) {
		const api = new BundleApi(bundle);
		api.speed = o.speed ?? 1;
		const [st, text] = await Promise.all([
			api.getState(),
			fetch(cassetteUrl ?? `${api.base}cassette.jsonl`, { cache: 'no-store' }).then((r) => {
				if (!r.ok) throw new Error(`Kazeta nenalezena (HTTP ${r.status})`);
				return r.text();
			})
		]);
		void api.loadQa();
		this.source?.stop();
		this.deck.stop();
		this.api = api;
		this.state = st;
		this.mode = 'replay';
		this.calls = {};
		const cassette = parseCassette(text);
		const src = new ReplaySource(cassette, {
			speed: o.speed ?? 1,
			autoplay: o.autoplay ?? false,
			clock: this.silent ? null : this.deck
		});
		this.source = src;
		src.start(this.sinkProxy());
		const jump = fromBeat ?? o.jump ?? null;
		if (jump) {
			const i = src.indexOfBeat(jump);
			if (i >= 0) src.goto(i, o.jumpAt ?? 0);
		}
		if (o.view) this.viewOverride = o.view;
	}

	/** "Přepnout na záznam": continue from the current beat from the cassette. */
	async switchToReplay() {
		if (this.mode === 'replay') return;
		const beat = this.core.beat?.id ?? null;
		this.source?.stop();
		try {
			await this.startReplay(LIVE_REPLAY_BUNDLE, null, { speed: 1 }, beat);
		} catch (err) {
			this.error = `Záznam není k dispozici: ${err instanceof Error ? err.message : err}`;
		}
	}

	private sinkProxy(): EventSink {
		return {
			reset: (r, m) => this.reset(r, m),
			apply: (e) => this.apply(e),
			status: (s) => this.statusUpdate(s)
		};
	}

	private liveSideEffects(events: Envelope[]) {
		for (const e of events) {
			if (e.type === 'story.beat' && (e.data as { mode?: Mode }).mode === 'replay') {
				void this.switchToReplay();
				return;
			}
			if (e.type === 'call.started' && e.call) {
				const d = e.data as { audio?: { mp3: string; peaks: string } | null };
				// Live: play the call audio in sync with the server pipeline (catch-up events don't).
				const fresh = Date.now() - Date.parse(e.ts) < 10_000;
				if (d.audio && fresh && this.liveAudioCall !== e.call) {
					this.liveAudioCall = e.call;
					void this.deck.start(d.audio, Math.max(0, (Date.now() - Date.parse(e.ts)) / 1000));
				}
			}
		}
	}

	// ---- data ----
	async loadCall(id: string, refresh = false): Promise<CallDetail | null> {
		if (this.calls[id] && !refresh) return this.calls[id];
		try {
			const c = await this.api.getCall(id);
			this.calls = { ...this.calls, [id]: c };
			if (c.audio?.peaks) void this.loadPeaks(c.audio.peaks);
			return c;
		} catch {
			return null;
		}
	}

	async loadPeaks(url: string) {
		if (this.peaks[url]) return;
		try {
			const p = await this.api.getPeaks(url);
			this.peaks = { ...this.peaks, [url]: p };
		} catch {
			/* waveform is optional */
		}
	}

	// ---- presenter controls ----
	next() {
		this.replay?.next();
	}
	prev() {
		this.replay?.prev();
	}
	gotoBeat(i: number) {
		this.replay?.goto(i);
	}
	setView(s: StepId) {
		this.viewOverride = s === stepForBeat(this.core.beat) ? null : s;
	}

	async approveRunbook(id: string) {
		if (this.replay) {
			this.replay.approve();
			return;
		}
		await this.api.approveRunbook(id, 'publikum');
	}

	/** Seek the call audio to a segment and play it (citation chip). */
	playSegment(callId: string, t0: number, t1: number | null = null) {
		const audio = this.core.calls[callId]?.started.audio ?? this.calls[callId]?.audio;
		if (!audio) return;
		void this.deck.snippet(audio.mp3, t0, t1);
	}

	destroy() {
		this.source?.stop();
		this.deck.stop();
	}
}
