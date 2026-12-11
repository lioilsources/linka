<script lang="ts">
	import type { ShownHint } from '../state/reducer';
	import { fmtMs, fmtNum, hintSourceLine } from '../state/selectors';

	let { hint, approved = [] }: { hint: ShownHint; approved?: string[] } = $props();
	const verified = $derived(hint.verified || hint.source === 'runbook');
</script>

<article class="hint" class:verified data-testid="hint-card">
	<div class="src">{hintSourceLine(hint, approved)}</div>
	<h3>{hint.title}</h3>
	<ol>
		{#each hint.steps as s, i (i)}<li>{s}</li>{/each}
	</ol>
	<div class="foot mono">
		<span>shoda {fmtNum(hint.score, 2)}</span>
		{#if hint.ms != null}<span>nalezeno za {fmtMs(hint.ms)}</span>{/if}
		{#if hint.source_call}<span>zdroj {hint.source_call}</span>{/if}
	</div>
</article>

<style>
	.hint {
		position: relative;
		border: 1px solid rgba(62, 199, 182, 0.45);
		background: linear-gradient(var(--teal-wash), var(--teal-wash)), var(--bg-2);
		border-radius: var(--r-m);
		padding: 1rem 1.1rem 0.9rem;
		animation: pulse 1.2s var(--ease) 1;
	}
	.src {
		font-size: 0.85rem;
		color: var(--teal-ink);
		font-weight: 500;
	}
	h3 {
		margin: 0.35rem 0 0.6rem;
		font-size: 1.15rem;
		line-height: 1.25;
		font-weight: 600;
	}
	ol {
		margin: 0;
		padding-left: 1.3rem;
		display: flex;
		flex-direction: column;
		gap: 0.4rem;
		font-size: 0.95rem;
	}
	li::marker {
		color: var(--teal);
		font-family: var(--mono);
	}
	.foot {
		margin-top: 0.8rem;
		display: flex;
		flex-wrap: wrap;
		gap: 0.3rem 1rem;
		font-size: 0.68rem;
		color: var(--ink-3);
	}
	@keyframes pulse {
		0% {
			box-shadow: 0 0 0 0 rgba(62, 199, 182, 0.55);
			transform: scale(0.98);
		}
		40% {
			box-shadow: 0 0 0 0.9rem rgba(62, 199, 182, 0);
			transform: scale(1);
		}
		100% {
			box-shadow: 0 0 0 0 rgba(62, 199, 182, 0);
		}
	}
</style>
