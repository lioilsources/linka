<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { DirectorApi } from '../../lib/api';
	import { App } from '../../lib/app.svelte';
	import { fmtClock, latestRunbook } from '../../lib/state/selectors';
	import type { Health } from '../../lib/types';

	const KEY = 'linka.directorKey';
	const app = new App(true);
	let key = $state('');
	let health = $state<Health | null>(null);
	let healthErr = $state(false);
	let busy = $state(false);
	let msg = $state<string | null>(null);
	let audienceOn = $state(true);
	let timer: ReturnType<typeof setInterval> | undefined;

	const api = $derived(new DirectorApi(key));
	const beats = $derived(app.state?.beats ?? []);
	const cur = $derived(app.core.beat);
	const runbook = $derived(latestRunbook(app.core));
	const questions = $derived([...app.core.questions].reverse());

	onMount(() => {
		key = localStorage.getItem(KEY) ?? '';
		void app.boot(new URL('/?mode=live', location.href));
		void poll();
		timer = setInterval(poll, 5000);
	});
	onDestroy(() => {
		clearInterval(timer);
		app.destroy();
	});

	async function poll() {
		try {
			health = await new DirectorApi(key).health();
			healthErr = false;
		} catch {
			healthErr = true;
		}
	}

	function saveKey() {
		localStorage.setItem(KEY, key);
		msg = 'Klíč uložen.';
	}

	async function act(label: string, fn: () => Promise<void>) {
		busy = true;
		msg = null;
		try {
			await fn();
			msg = `${label}: hotovo`;
		} catch (e) {
			msg = `${label}: ${e instanceof Error ? e.message : e}`;
		} finally {
			busy = false;
		}
	}

	function onkey(e: KeyboardEvent) {
		const t = e.target as HTMLElement | null;
		if (t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA')) return;
		if (e.key === ' ') {
			e.preventDefault();
			void act('Další krok', () => api.beat(1));
		} else if (e.key === 'r' || e.key === 'R') {
			void act('Přepnout na záznam', () => api.replay());
		}
	}

	const DEPS: { k: keyof Health; label: string }[] = [
		{ k: 'llm', label: 'LLM' },
		{ k: 'asr', label: 'Přepis' },
		{ k: 'embed', label: 'Embeddingy' },
		{ k: 'db', label: 'Databáze' },
		{ k: 'gpu', label: 'Karta' }
	];
</script>

<svelte:window onkeydown={onkey} />
<svelte:head><title>Linka · řízení</title></svelte:head>

<div class="dir">
	<header>
		<h1>Řízení dema</h1>
		<div class="now">
			{#if cur}<strong>{cur.id}</strong> {cur.title}{:else}<span class="faint">bez kroku</span>{/if}
			<span class="mono faint">{fmtClock(app.core.st)}</span>
			<span class="conn" class:ok={app.status.connected}>{app.status.connected ? 'spojeno' : 'nespojeno'}</span>
		</div>
	</header>

	<section class="key">
		<label for="k">Klíč režiséra</label>
		<input id="k" type="password" bind:value={key} autocomplete="off" />
		<button class="btn" onclick={saveKey}>Uložit</button>
	</section>

	<section class="health" aria-label="Stav závislostí">
		{#each DEPS as d (d.k)}
			{@const v = healthErr ? 'down' : (health?.[d.k] as string | undefined)}
			<div class="dep" class:ok={v === 'ok'} class:down={v && v !== 'ok'}>
				<span class="light"></span>{d.label}
			</div>
		{/each}
	</section>

	<section class="main-ctl">
		<button class="btn big" disabled={busy} onclick={() => act('Předchozí krok', () => api.beat(-1))}>Předchozí</button>
		<button class="btn big live" disabled={busy} onclick={() => act('Další krok', () => api.beat(1))}>Další krok <kbd>mezerník</kbd></button>
		<button class="btn big" disabled={busy} onclick={() => act('Přepnout na záznam', () => api.replay())}>Přepnout na záznam <kbd>R</kbd></button>
		<button
			class="btn big"
			disabled={busy}
			onclick={() => confirm('Opravdu resetovat demo? Začne nový běh.') && act('Reset', () => api.reset())}>Reset</button
		>
	</section>

	<section class="beats">
		{#each beats as b (b.id)}
			<button class="beat" class:on={cur?.id === b.id} onclick={() => act(`Krok ${b.id}`, () => api.beatIndex(b.index))}>
				<span class="mono">{b.id}</span>
				<span>{b.title}</span>
				{#if b.note}<span class="note faint">{b.note}</span>{/if}
			</button>
		{/each}
	</section>

	<section class="row">
		<div class="box">
			<h2>Runbook</h2>
			{#if runbook}
				<p>{runbook.runbook_id} v{runbook.version}: {runbook.title}</p>
				{#if runbook.approved}
					<p class="ok">Schváleno ({runbook.approved.by})</p>
				{:else}
					<button class="btn primary" disabled={busy} onclick={() => act('Schválení', () => api.approve(runbook.runbook_id))}>Schválit runbook</button>
				{/if}
			{:else}
				<p class="faint">Zatím žádný návrh.</p>
			{/if}
		</div>

		<div class="box">
			<h2>Otázky z publika</h2>
			<label class="toggle">
				<input
					type="checkbox"
					bind:checked={audienceOn}
					onchange={() => act(audienceOn ? 'Otázky zapnuty' : 'Otázky vypnuty', () => api.audience(audienceOn))}
				/>
				Přijímat otázky
			</label>
			<ul class="qs">
				{#each questions as q (q.qid)}
					<li>
						<span class="qt">{q.text}</span>
						<span class="faint st">{q.status ?? 'queued'}</span>
						<span class="qa">
							<button class="btn" onclick={() => act('Zobrazit', () => api.moderate(q.qid, 'show'))}>Zobrazit</button>
							<button class="btn" onclick={() => act('Skrýt', () => api.moderate(q.qid, 'hide'))}>Skrýt</button>
							<button class="btn" onclick={() => act('Odpovědět', () => api.moderate(q.qid, 'answer'))}>Odpovědět</button>
						</span>
					</li>
				{:else}
					<li class="faint">Žádné otázky.</li>
				{/each}
			</ul>
		</div>
	</section>

	{#if msg}<p class="msg" role="status">{msg}</p>{/if}
</div>

<style>
	.dir {
		max-width: 64rem;
		margin: 0 auto;
		padding: 1.2rem;
		display: flex;
		flex-direction: column;
		gap: 1.2rem;
		font-size: 0.85rem;
	}
	header {
		display: flex;
		justify-content: space-between;
		align-items: baseline;
		flex-wrap: wrap;
		gap: 1rem;
	}
	h1 {
		margin: 0;
		font-size: 1.4rem;
	}
	h2 {
		font-size: 1rem;
		margin: 0 0 0.6rem;
	}
	.now {
		display: flex;
		gap: 0.8rem;
		align-items: baseline;
	}
	.conn {
		color: var(--ink-3);
	}
	.conn.ok {
		color: var(--teal-ink);
	}
	.key {
		display: flex;
		gap: 0.6rem;
		align-items: center;
	}
	input[type='password'] {
		background: var(--bg-2);
		border: 1px solid var(--line-2);
		border-radius: var(--r-s);
		padding: 0.35rem 0.6rem;
	}
	.health {
		display: flex;
		gap: 1.2rem;
		flex-wrap: wrap;
	}
	.dep {
		display: flex;
		gap: 0.4rem;
		align-items: center;
		color: var(--ink-2);
	}
	.light {
		width: 0.8rem;
		height: 0.8rem;
		border-radius: 50%;
		background: var(--bg-3);
		border: 1px solid var(--line-2);
	}
	.dep.ok .light {
		background: var(--teal);
		border-color: var(--teal);
	}
	.dep.down .light {
		background: var(--amber);
		border-color: var(--amber);
	}
	.main-ctl {
		display: grid;
		grid-template-columns: repeat(4, 1fr);
		gap: 0.6rem;
	}
	.big {
		justify-content: center;
		padding: 0.9rem;
		font-size: 1rem;
	}
	kbd {
		font-family: var(--mono);
		font-size: 0.7rem;
		opacity: 0.7;
	}
	.beats {
		display: grid;
		grid-template-columns: repeat(3, 1fr);
		gap: 0.4rem;
	}
	.beat {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: 0.15rem;
		text-align: left;
		background: var(--bg-2);
		border: 1px solid var(--line);
		border-radius: var(--r-s);
		padding: 0.5rem 0.7rem;
	}
	.beat.on {
		border-color: var(--amber);
		background: var(--amber-wash);
	}
	.note {
		font-size: 0.72rem;
	}
	.row {
		display: grid;
		grid-template-columns: 1fr 1.6fr;
		gap: 1rem;
	}
	.box {
		background: var(--bg-2);
		border: 1px solid var(--line);
		border-radius: var(--r-m);
		padding: 0.9rem;
	}
	.box p {
		margin: 0 0 0.6rem;
	}
	.ok {
		color: var(--teal-ink);
	}
	.qs {
		list-style: none;
		padding: 0;
		margin: 0.6rem 0 0;
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}
	.qs li {
		display: grid;
		grid-template-columns: 1fr auto;
		gap: 0.3rem;
	}
	.qa {
		grid-column: 1 / -1;
		display: flex;
		gap: 0.3rem;
	}
	.qa .btn {
		font-size: 0.72rem;
		padding: 0.2rem 0.5rem;
	}
	.msg {
		color: var(--ink-2);
	}
	@media (max-width: 700px) {
		.main-ctl,
		.beats,
		.row {
			grid-template-columns: 1fr 1fr;
		}
	}
</style>
