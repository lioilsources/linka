<script lang="ts">
	import type { Peaks } from '../types';

	let {
		peaks,
		time,
		duration,
		onseek
	}: { peaks: Peaks | null; time: number; duration: number; onseek?: (t: number) => void } = $props();

	let canvas: HTMLCanvasElement | undefined = $state();
	let w = $state(0);
	let h = $state(0);

	// Two channels: operator above the axis, customer below (amber = the live voice on the line).
	$effect(() => {
		const c = canvas;
		if (!c || !w || !h) return;
		const dpr = window.devicePixelRatio || 1;
		c.width = Math.round(w * dpr);
		c.height = Math.round(h * dpr);
		const g = c.getContext('2d');
		if (!g) return;
		g.setTransform(dpr, 0, 0, dpr, 0, 0);
		g.clearRect(0, 0, w, h);
		const mid = h / 2;
		const dur = Math.max(duration, peaks?.duration_s ?? 0, 1);
		const bar = 3;
		const gap = 2;
		const n = Math.floor(w / (bar + gap));
		const playedX = (time / dur) * w;
		const css = getComputedStyle(c);
		const colA = css.getPropertyValue('--ink-2').trim() || '#b4b9c0';
		const colC = css.getPropertyValue('--amber').trim() || '#f2a93b';
		const dim = css.getPropertyValue('--line-2').trim() || '#4a515b';
		g.fillStyle = dim;
		g.fillRect(0, mid - 0.5, w, 1);
		if (!peaks) return;
		const sample = (arr: number[], i: number) => {
			const a = Math.floor((i / n) * dur * peaks.rate);
			const b = Math.max(a + 1, Math.floor(((i + 1) / n) * dur * peaks.rate));
			let m = 0;
			for (let k = a; k < b && k < arr.length; k++) m = Math.max(m, arr[k]);
			return m;
		};
		for (let i = 0; i < n; i++) {
			const x = i * (bar + gap);
			const played = x <= playedX;
			const ah = Math.max(1, sample(peaks.agent, i) * (mid - 4));
			const ch = Math.max(1, sample(peaks.customer, i) * (mid - 4));
			g.globalAlpha = played ? 1 : 0.28;
			g.fillStyle = colA;
			g.fillRect(x, mid - ah - 1, bar, ah);
			g.fillStyle = colC;
			g.fillRect(x, mid + 1, bar, ch);
		}
		g.globalAlpha = 1;
	});

	function click(e: MouseEvent) {
		if (!onseek || !canvas) return;
		const r = canvas.getBoundingClientRect();
		const dur = Math.max(duration, peaks?.duration_s ?? 0, 1);
		onseek(((e.clientX - r.left) / r.width) * dur);
	}
</script>

<div class="wave" bind:clientWidth={w} bind:clientHeight={h}>
	<canvas bind:this={canvas} style:width="{w}px" style:height="{h}px" onclick={click} class:seekable={!!onseek}></canvas>
	<div class="head" style:left="{Math.min(100, (time / Math.max(duration, peaks?.duration_s ?? 0, 1)) * 100)}%"></div>
	<span class="lab a">Operátor</span>
	<span class="lab c">Zákazník</span>
</div>

<style>
	.wave {
		position: relative;
		width: 100%;
		height: 100%;
		min-height: 3rem;
	}
	canvas {
		position: absolute;
		inset: 0;
		display: block;
	}
	canvas.seekable {
		cursor: pointer;
	}
	.head {
		position: absolute;
		top: 0;
		bottom: 0;
		width: 2px;
		margin-left: -1px;
		background: var(--ink);
		pointer-events: none;
	}
	.lab {
		position: absolute;
		left: -5rem;
		width: 4.4rem;
		text-align: right;
		font-size: 0.7rem;
		color: var(--ink-3);
		pointer-events: none;
	}
	.lab.a {
		top: 18%;
	}
	.lab.c {
		bottom: 18%;
		color: var(--amber);
	}
</style>
