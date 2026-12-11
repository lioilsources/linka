import { readSse } from '../source/sse';
import type { AnswerDone, AppStateJson, CallDetail, Citation, Health, Peaks, QaCache, QaCacheEntry } from '../types';

export interface AnswerHandlers {
	onToken(text: string): void;
	onCitations(items: Citation[]): void;
	onDone(d: AnswerDone): void;
	onError(msg: string): void;
}

export type Scope = 'call' | 'all';
export type BotKind = 'internal' | 'customer';
export type BotPhase = 'before' | 'after';

/** Same shapes over HTTP (live) or from the static bundle (replay), api.md. */
export interface Api {
	readonly kind: 'http' | 'bundle';
	/** Free-text questions are possible (live only). */
	readonly freeQuestions: boolean;
	getState(): Promise<AppStateJson>;
	getCall(id: string): Promise<CallDetail>;
	getPeaks(url: string): Promise<Peaks>;
	audioUrl(path: string): string;
	ask(callId: string, question: string, scope: Scope, h: AnswerHandlers, signal?: AbortSignal): Promise<void>;
	chat(
		bot: BotKind,
		messages: { role: string; content: string }[],
		phase: BotPhase,
		h: AnswerHandlers,
		signal?: AbortSignal
	): Promise<void>;
	approveRunbook(id: string, by: string): Promise<void>;
	/** Questions with recorded answers (bundle only), by cache key prefix. */
	cachedQuestions(prefix: string): string[];
}

async function getJson<T>(url: string, init?: RequestInit): Promise<T> {
	const res = await fetch(url, { cache: 'no-store', ...init });
	if (!res.ok) throw new Error(`${url}: HTTP ${res.status}`);
	return (await res.json()) as T;
}

function dispatch(h: AnswerHandlers, event: string, data: string) {
	let v: unknown;
	try {
		v = JSON.parse(data);
	} catch {
		return;
	}
	const o = v as Record<string, unknown>;
	if (event === 'token') h.onToken(String(o.text ?? ''));
	else if (event === 'citations') h.onCitations((o.items as Citation[]) ?? []);
	else if (event === 'done') h.onDone(o as unknown as AnswerDone);
	else if (event === 'error') h.onError(String(o.error ?? 'chyba'));
}

export class HttpApi implements Api {
	readonly kind = 'http' as const;
	readonly freeQuestions = true;
	constructor(private base = '') {}

	getState() {
		return getJson<AppStateJson>(`${this.base}/api/state`);
	}
	getCall(id: string) {
		return getJson<CallDetail>(`${this.base}/api/calls/${encodeURIComponent(id)}`);
	}
	getPeaks(url: string) {
		return getJson<Peaks>(this.audioUrl(url));
	}
	audioUrl(path: string) {
		return path.startsWith('/') ? `${this.base}${path}` : path;
	}
	private async stream(url: string, body: unknown, h: AnswerHandlers, signal?: AbortSignal) {
		try {
			const res = await fetch(`${this.base}${url}`, {
				method: 'POST',
				headers: { 'Content-Type': 'application/json', Accept: 'text/event-stream' },
				body: JSON.stringify(body),
				signal
			});
			if (!res.ok) {
				let msg = `HTTP ${res.status}`;
				try {
					msg = ((await res.json()) as { error?: string }).error ?? msg;
				} catch {
					/* not JSON */
				}
				h.onError(msg);
				return;
			}
			await readSse(res, (m) => dispatch(h, m.event, m.data), signal);
		} catch (err) {
			if (signal?.aborted) return;
			h.onError(err instanceof Error ? err.message : String(err));
		}
	}
	ask(callId: string, question: string, scope: Scope, h: AnswerHandlers, signal?: AbortSignal) {
		return this.stream(`/api/calls/${encodeURIComponent(callId)}/ask`, { question, scope }, h, signal);
	}
	chat(bot: BotKind, messages: { role: string; content: string }[], _phase: BotPhase, h: AnswerHandlers, signal?: AbortSignal) {
		return this.stream('/api/chat', { bot, messages }, h, signal);
	}
	async approveRunbook(id: string, by: string) {
		const res = await fetch(`${this.base}/api/runbooks/${encodeURIComponent(id)}/approve`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ by })
		});
		if (!res.ok) throw new Error(`Schválení selhalo (HTTP ${res.status})`);
	}
	cachedQuestions() {
		return [];
	}
}

/** Plays a recorded answer with its token timing. */
export async function playCached(
	entry: QaCacheEntry | undefined,
	h: AnswerHandlers,
	speed = 1,
	signal?: AbortSignal
): Promise<void> {
	if (!entry) {
		h.onError('Na tuhle otázku záznam odpověď nemá.');
		return;
	}
	const start = performance.now();
	for (const t of entry.tokens) {
		const wait = t.t_ms / speed - (performance.now() - start);
		if (wait > 0) await new Promise((r) => setTimeout(r, wait));
		if (signal?.aborted) return;
		h.onToken(t.text);
	}
	h.onCitations(entry.citations?.items ?? []);
	h.onDone(entry.done);
}

/** Static bundle: state.json, calls/<id>.json, qa_cache.json, audio/… under `base`. */
export class BundleApi implements Api {
	readonly kind = 'bundle' as const;
	readonly freeQuestions = false;
	private qa: QaCache | null = null;
	private qaPromise: Promise<QaCache> | null = null;
	speed = 1;

	constructor(readonly base: string) {
		if (!this.base.endsWith('/')) this.base += '/';
	}

	getState() {
		return getJson<AppStateJson>(`${this.base}state.json`);
	}
	getCall(id: string) {
		return getJson<CallDetail>(`${this.base}calls/${encodeURIComponent(id)}.json`);
	}
	getPeaks(url: string) {
		return getJson<Peaks>(this.audioUrl(url));
	}
	audioUrl(path: string) {
		// /audio/c-00412.mp3 → <base>audio/c-00412.mp3
		if (/^https?:/.test(path)) return path;
		return this.base + path.replace(/^\//, '');
	}
	loadQa(): Promise<QaCache> {
		if (this.qa) return Promise.resolve(this.qa);
		this.qaPromise ??= getJson<QaCache>(`${this.base}qa_cache.json`)
			.catch(() => ({}) as QaCache)
			.then((q) => (this.qa = q));
		return this.qaPromise;
	}
	async ask(callId: string, question: string, scope: Scope, h: AnswerHandlers, signal?: AbortSignal) {
		const qa = await this.loadQa();
		const key = scope === 'call' ? `call:${callId}:${question}` : `all:-:${question}`;
		await playCached(qa[key], h, this.speed, signal);
	}
	async chat(
		bot: BotKind,
		messages: { role: string; content: string }[],
		phase: BotPhase,
		h: AnswerHandlers,
		signal?: AbortSignal
	) {
		const qa = await this.loadQa();
		const q = [...messages].reverse().find((m) => m.role === 'user')?.content ?? '';
		await playCached(qa[`bot:${bot}:${phase}:${q}`], h, this.speed, signal);
	}
	async approveRunbook() {
		// Replay: approval is driven by the cassette (ReplaySource gate).
	}
	cachedQuestions(prefix: string): string[] {
		if (!this.qa) return [];
		return Object.keys(this.qa)
			.filter((k) => k.startsWith(prefix))
			.map((k) => k.slice(prefix.length));
	}
}

// ---- director (live only) ----

export class DirectorApi {
	constructor(
		private key: string,
		private base = ''
	) {}
	private async post(path: string, body: unknown = {}) {
		const res = await fetch(`${this.base}${path}`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json', 'X-Director-Key': this.key },
			body: JSON.stringify(body)
		});
		if (!res.ok) {
			let msg = `HTTP ${res.status}`;
			try {
				msg = ((await res.json()) as { error?: string }).error ?? msg;
			} catch {
				/* not JSON */
			}
			throw new Error(msg);
		}
	}
	beat(delta: 1 | -1) {
		return this.post('/api/director/beat', { delta });
	}
	beatIndex(index: number) {
		return this.post('/api/director/beat', { index });
	}
	reset() {
		return this.post('/api/director/reset');
	}
	audience(enabled: boolean) {
		return this.post('/api/director/audience', { enabled });
	}
	moderate(qid: string, action: 'show' | 'hide' | 'answer') {
		return this.post('/api/director/audience', { qid, action });
	}
	replay() {
		return this.post('/api/director/replay');
	}
	approve(id: string) {
		return this.post(`/api/runbooks/${encodeURIComponent(id)}/approve`, { by: 'director' });
	}
	async health(): Promise<Health> {
		return getJson<Health>(`${this.base}/healthz`);
	}
}
