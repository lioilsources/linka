<script lang="ts">
	import { sentimentCurve } from '../state/selectors';

	let {
		segCount,
		sentiment,
		onpick
	}: {
		segCount: number;
		sentiment: { start: number; end: number; turning_point_seq: number | null };
		onpick?: (seq: number) => void;
	} = $props();

	const W = 640;
	const H = 120;
	const pts = $derived(sentimentCurve(segCount, sentiment));
	const x = (seq: number) => 10 + ((seq - 1) / Math.max(1, pts.length - 1)) * (W - 20);
	const y = (v: number) => H / 2 - (v / 2) * (H / 2 - 12);
	const d = $derived(pts.map((p, i) => `${i ? 'L' : 'M'}${x(p.seq).toFixed(1)},${y(p.v).toFixed(1)}`).join(' '));
	const tp = $derived(sentiment.turning_point_seq);
	const tpV = $derived(tp ? (pts.find((p) => p.seq === tp)?.v ?? 0) : 0);
</script>

<svg viewBox="0 0 {W} {H}" class="curve" role="img" aria-label="Nálada zákazníka během hovoru">
	<line x1="10" x2={W - 10} y1={H / 2} y2={H / 2} class="zero" />
	<text x="10" y="16" class="lab">spokojený</text>
	<text x="10" y={H - 4} class="lab">rozzlobený</text>
	<path {d} class="ln" />
	{#if tp}
		<g class="tp" role="button" tabindex="0" onclick={() => onpick?.(tp)} onkeydown={(e) => e.key === 'Enter' && onpick?.(tp)}>
			<line x1={x(tp)} x2={x(tp)} y1="6" y2={H - 6} />
			<circle cx={x(tp)} cy={y(tpV)} r="5" />
			<text x={x(tp) + 10} y={y(tpV) - 10}>obrat s{tp}</text>
		</g>
	{/if}
</svg>

<style>
	.curve {
		width: 100%;
		height: auto;
		max-height: 8rem;
		display: block;
		overflow: visible;
	}
	.zero {
		stroke: var(--line-2);
		stroke-dasharray: 3 4;
	}
	.lab {
		fill: var(--ink-3);
		font-size: 17px;
	}
	.ln {
		fill: none;
		stroke: var(--teal);
		stroke-width: 2.5;
		stroke-linejoin: round;
	}
	.tp {
		cursor: pointer;
	}
	.tp line {
		stroke: var(--teal);
		stroke-opacity: 0.4;
	}
	.tp circle {
		fill: var(--bg);
		stroke: var(--teal-ink);
		stroke-width: 2.5;
	}
	.tp text {
		fill: var(--teal-ink);
		font-size: 18px;
		font-family: var(--mono);
	}
</style>
