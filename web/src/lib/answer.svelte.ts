import type { AnswerHandlers } from './api';
import type { AnswerDone, Citation } from './types';

/** Streaming answer state (ask, chat). */
export class AnswerState {
	text = $state('');
	citations = $state.raw<Citation[]>([]);
	done = $state.raw<AnswerDone | null>(null);
	error = $state<string | null>(null);
	busy = $state(false);
	question = $state('');
	private ctrl: AbortController | null = null;

	async run(question: string, fn: (h: AnswerHandlers, signal: AbortSignal) => Promise<void>) {
		this.ctrl?.abort();
		const ctrl = new AbortController();
		this.ctrl = ctrl;
		this.question = question;
		this.text = '';
		this.citations = [];
		this.done = null;
		this.error = null;
		this.busy = true;
		const alive = () => this.ctrl === ctrl;
		try {
			await fn(
				{
					onToken: (t) => alive() && (this.text += t),
					onCitations: (c) => alive() && (this.citations = c),
					onDone: (d) => {
						if (!alive()) return;
						this.done = d;
						if (d.answer) this.text = d.answer;
					},
					onError: (m) => alive() && (this.error = m)
				},
				ctrl.signal
			);
		} finally {
			if (alive()) this.busy = false;
		}
	}

	clear() {
		this.ctrl?.abort();
		this.ctrl = null;
		this.text = '';
		this.citations = [];
		this.done = null;
		this.error = null;
		this.busy = false;
		this.question = '';
	}
}

export type Part = { kind: 'text'; text: string } | { kind: 'ref'; ref: string };

const REF = /\[(s\d+|H-[A-Za-z0-9-]+|RB-\d+|KB-\d+)\]/g;

/** Split answer text into text and reference parts ([s12], [H-c-00412], [RB-1], [KB-07]). */
export function splitRefs(text: string): Part[] {
	const out: Part[] = [];
	let last = 0;
	for (const m of text.matchAll(REF)) {
		if (m.index! > last) out.push({ kind: 'text', text: text.slice(last, m.index) });
		out.push({ kind: 'ref', ref: m[1] });
		last = m.index! + m[0].length;
	}
	if (last < text.length) out.push({ kind: 'text', text: text.slice(last) });
	return out;
}
