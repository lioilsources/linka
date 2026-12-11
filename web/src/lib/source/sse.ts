// Incremental SSE parser (text/event-stream), used for /api/events and the
// ask/chat answer streams. fetch-based so any `event:` name gets through.

export interface SseMessage {
	event: string;
	id: string | null;
	data: string;
}

export class SseParser {
	private buf = '';
	private event = '';
	private data: string[] = [];
	private id: string | null = null;

	/** Feed a chunk, get completed messages. */
	push(chunk: string): SseMessage[] {
		this.buf += chunk;
		const out: SseMessage[] = [];
		let nl: number;
		while ((nl = this.buf.search(/\r\n|\r|\n/)) >= 0) {
			const line = this.buf.slice(0, nl);
			const len = this.buf[nl] === '\r' && this.buf[nl + 1] === '\n' ? 2 : 1;
			this.buf = this.buf.slice(nl + len);
			if (line === '') {
				if (this.data.length) {
					out.push({ event: this.event || 'message', id: this.id, data: this.data.join('\n') });
				}
				this.event = '';
				this.data = [];
				continue;
			}
			if (line.startsWith(':')) continue;
			const i = line.indexOf(':');
			const field = i < 0 ? line : line.slice(0, i);
			let value = i < 0 ? '' : line.slice(i + 1);
			if (value.startsWith(' ')) value = value.slice(1);
			if (field === 'event') this.event = value;
			else if (field === 'data') this.data.push(value);
			else if (field === 'id') this.id = value;
		}
		return out;
	}
}

/** Read an SSE response body, calling `onMessage` per message. Resolves at end of stream. */
export async function readSse(
	res: Response,
	onMessage: (m: SseMessage) => void,
	signal?: AbortSignal
): Promise<void> {
	if (!res.body) throw new Error('empty SSE body');
	const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
	const p = new SseParser();
	try {
		for (;;) {
			if (signal?.aborted) break;
			const { value, done } = await reader.read();
			if (done) break;
			for (const m of p.push(value)) onMessage(m);
		}
	} finally {
		reader.releaseLock();
	}
}
