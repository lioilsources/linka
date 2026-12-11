<script lang="ts">
	import { splitRefs } from '../answer.svelte';
	import type { Citation } from '../types';

	let {
		text,
		citations,
		busy = false,
		onref
	}: { text: string; citations: Citation[]; busy?: boolean; onref?: (c: Citation | null, ref: string) => void } = $props();

	const parts = $derived(splitRefs(text));
	const byRef = $derived(new Map(citations.map((c) => [c.ref, c])));
	const show = (ref: string) => {
		const c = byRef.get(ref);
		if (c?.kind === 'call' && c.call) return c.call;
		return ref;
	};
</script>

<p class="ans">
	{#each parts as p, i (i)}
		{#if p.kind === 'text'}{p.text}{:else}
			{@const c = byRef.get(p.ref) ?? null}
			<button class="ref" class:play={p.ref.startsWith('s')} title={c?.title ?? ''} onclick={() => onref?.(c, p.ref)}>
				{#if p.ref.startsWith('s')}<span aria-hidden="true">▶</span>{/if}{show(p.ref)}
			</button>
		{/if}
	{/each}{#if busy}<span class="caret" aria-hidden="true"></span>{/if}
</p>

<style>
	.ans {
		margin: 0;
		white-space: pre-wrap;
	}
	.ref.play span {
		font-size: 0.7em;
	}
	.caret {
		display: inline-block;
		width: 0.5em;
		height: 1em;
		background: var(--teal);
		vertical-align: -0.12em;
		margin-left: 0.1em;
		animation: blink 0.9s steps(2) infinite;
	}
	@keyframes blink {
		50% {
			opacity: 0;
		}
	}
</style>
