<script lang="ts">
	import { useApp } from '../ctx';

	const app = useApp();
	const rp = $derived(app.replay);
	const st = $derived(app.status);
	const beats = $derived(app.state?.beats ?? []);
	const cur = $derived(app.core.beat);
</script>

<footer class="foot">
	<div class="legal">
		<strong>Syntetická data</strong>
		{#each app.state?.attribution ?? [] as a (a)}<span class="attr">{a}</span>{/each}
	</div>
	<div class="ctl">
		{#if rp}
			<div class="beats" role="group" aria-label="Kroky scénáře">
				{#each beats as b, i (b.id)}
					<button
						class="beat"
						class:on={cur?.id === b.id}
						title={b.title}
						onclick={() => app.gotoBeat(rp.indexOfBeat(b.id) >= 0 ? rp.indexOfBeat(b.id) : i)}>{b.id}</button
					>
				{/each}
			</div>
			<span class="hint" data-testid="replay-status">
				{#if st.waiting === 'approval'}Čeká na schválení runbooku{:else if st.waiting === 'next'}Mezerník = další krok{:else if st.ended}Konec záznamu{:else}{cur?.title ?? ''}{/if}
			</span>
		{:else}
			<span class="conn" class:ok={st.connected}>{st.connected ? 'Spojeno se serverem' : 'Připojuji se…'}</span>
		{/if}
	</div>
</footer>

<style>
	.foot {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 2rem;
		padding: 0.45rem 1.6rem;
		border-top: 1px solid var(--line);
		font-size: 0.72rem;
		color: var(--ink-3);
	}
	.legal {
		display: flex;
		gap: 1rem;
		align-items: baseline;
		min-width: 0;
		overflow: hidden;
		white-space: nowrap;
		text-overflow: ellipsis;
	}
	.legal strong {
		color: var(--ink-2);
		font-weight: 600;
	}
	.ctl {
		display: flex;
		align-items: center;
		gap: 1rem;
		flex: none;
	}
	.beats {
		display: flex;
		gap: 0.15rem;
	}
	.beat {
		font-family: var(--mono);
		font-size: 0.68rem;
		background: none;
		border: 1px solid transparent;
		color: var(--ink-3);
		border-radius: 0.25rem;
		padding: 0.05rem 0.3rem;
	}
	.beat:hover {
		color: var(--ink);
	}
	.beat.on {
		color: var(--ink);
		border-color: var(--line-2);
	}
	.hint {
		min-width: 12rem;
		text-align: right;
		color: var(--ink-2);
	}
	.conn::before {
		content: '';
		display: inline-block;
		width: 0.45rem;
		height: 0.45rem;
		border-radius: 50%;
		border: 1px solid var(--ink-3);
		margin-right: 0.4rem;
	}
	.conn.ok::before {
		background: var(--teal);
	}
</style>
