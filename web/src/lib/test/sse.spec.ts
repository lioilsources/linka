import { describe, expect, it } from 'vitest';
import { SseParser } from '../source/sse';

describe('SseParser', () => {
	it('parses events split across chunks, ids, comments and multi-line data', () => {
		const p = new SseParser();
		const out = [
			...p.push(': keep-alive\n\nevent: call.ended\nid: 5\nda'),
			...p.push('ta: {"a":1}\n\nevent: token\r\ndata: line1\r\ndata: line2\r\n\r\n'),
			...p.push('data: plain\n\n')
		];
		expect(out).toEqual([
			{ event: 'call.ended', id: '5', data: '{"a":1}' },
			{ event: 'token', id: '5', data: 'line1\nline2' },
			{ event: 'message', id: '5', data: 'plain' }
		]);
	});
});
