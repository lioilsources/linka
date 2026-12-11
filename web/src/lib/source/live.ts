import { toEnvelope } from '../events';
import type { Envelope } from '../types';
import { readSse } from './sse';
import type { EventSink, EventSource } from './types';

/**
 * LiveSource: SSE from /api/events. Reconnects with Last-Event-ID / ?since=,
 * resets the sink when the server starts a new run.
 */
export class LiveSource implements EventSource {
	readonly mode = 'live' as const;
	private ctrl: AbortController | null = null;
	private lastId = 0;
	private run: number | null = null;
	private stopped = false;
	private backoff = 500;

	constructor(
		private url = '/api/events',
		private fetchImpl: typeof fetch = (...a) => fetch(...a)
	) {}

	start(sink: EventSink): void {
		this.stopped = false;
		void this.loop(sink);
	}

	stop(): void {
		this.stopped = true;
		this.ctrl?.abort();
	}

	private async loop(sink: EventSink) {
		while (!this.stopped) {
			this.ctrl = new AbortController();
			try {
				const u = this.lastId > 0 ? `${this.url}?since=${this.lastId}` : this.url;
				const headers: Record<string, string> = { Accept: 'text/event-stream' };
				if (this.lastId > 0) headers['Last-Event-ID'] = String(this.lastId);
				const res = await this.fetchImpl(u, { headers, signal: this.ctrl.signal, cache: 'no-store' });
				if (!res.ok) throw new Error(`HTTP ${res.status}`);
				sink.status?.({ connected: true, error: null });
				this.backoff = 500;
				let batch: Envelope[] = [];
				let flushTimer: ReturnType<typeof setTimeout> | null = null;
				const flush = () => {
					flushTimer = null;
					if (batch.length) {
						const b = batch;
						batch = [];
						sink.apply(b);
					}
				};
				await readSse(
					res,
					(m) => {
						let env: Envelope;
						try {
							env = toEnvelope(JSON.parse(m.data));
						} catch {
							return; // malformed or keep-alive
						}
						if (this.run !== null && env.run !== this.run) {
							// New run: discard everything, start over.
							flush();
							this.run = env.run;
							this.lastId = 0;
							sink.reset(env.run, 'live');
						} else if (this.run === null) {
							this.run = env.run;
						}
						if (env.id <= this.lastId) return;
						this.lastId = env.id;
						batch.push(env);
						// Coalesce bursts (catch-up after reconnect) into one state update per frame.
						if (!flushTimer) flushTimer = setTimeout(flush, 16);
					},
					this.ctrl.signal
				);
				flush();
			} catch (err) {
				if (this.stopped) return;
				sink.status?.({ connected: false, error: err instanceof Error ? err.message : String(err) });
			}
			if (this.stopped) return;
			sink.status?.({ connected: false });
			await new Promise((r) => setTimeout(r, this.backoff));
			this.backoff = Math.min(this.backoff * 2, 5000);
		}
	}
}
