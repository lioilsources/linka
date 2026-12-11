<script lang="ts">
	import { AnswerState } from '../answer.svelte';
	import { useApp } from '../ctx';
	import { flowCall, fmtDur, fmtMs, fmtNum, hintFromCall, runbookForCluster } from '../state/selectors';
	import AnswerText from '../ui/AnswerText.svelte';

	const app = useApp();
	const core = $derived(app.core);
	const call = $derived(flowCall(core));

	interface Stop {
		label: string;
		reached: boolean;
		metric: string;
		sub: string;
	}

	const next = $derived(call ? hintFromCall(core, call.id) : null);
	const clusterId = $derived(call?.completed?.cluster_id ?? null);
	const cluster = $derived(clusterId ? core.clusters[clusterId] : null);
	const runbook = $derived(runbookForCluster(core, clusterId));

	const stops = $derived.by<Stop[]>(() => {
		if (!call) return [];
		const st = call.stages;
		const asr = call.segments.filter((s) => s.asr_ms != null);
		const asrAvg = asr.length ? asr.reduce((a, s) => a + (s.asr_ms ?? 0), 0) / asr.length : null;
		const an = st.analysis?.done;
		const analysis = call.analysis;
		return [
			{ label: 'Hovor', reached: true, metric: fmtDur(call.ended?.duration_s ?? null), sub: call.started.agent.short },
			{
				label: 'Přepis',
				reached: call.segments.length > 0,
				metric: `${call.segments.length} replik`,
				sub: asrAvg != null ? `${fmtMs(asrAvg)} na repliku` : ''
			},
			{
				label: 'Analýza',
				reached: !!an || !!analysis,
				metric: fmtMs(an?.ms ?? call.analysisLatencyMs),
				sub: an ? `${fmtNum(an.tokens_in)} → ${fmtNum(an.tokens_out)} tokenů` : ''
			},
			{
				label: 'Maskování',
				reached: !!st.mask?.done,
				metric: fmtMs(st.mask?.done?.ms),
				sub: analysis ? `skryto ${analysis.pii.length} údajů` : ''
			},
			{
				label: 'Index',
				reached: !!call.indexed,
				metric: call.indexed ? `+${fmtMs(call.indexed.ms_from_call_end)}` : '—',
				sub: call.indexed ? `od konce hovoru, ${call.indexed.chunks} úryvků` : ''
			},
			{
				label: 'Nápověda dalšímu',
				reached: !!next,
				metric: next ? fmtMs(next.hint.ms) : '—',
				sub: next ? `${next.call.started.agent.short}, ${fmtDur(next.hint.at_call_s)} do hovoru` : 'čeká na podobný hovor'
			},
			{
				label: 'Cluster',
				reached: !!cluster,
				metric: cluster ? `${fmtNum(cluster.count)} hovorů` : '—',
				sub: cluster ? (cluster.status === 'emerging' ? 'nový případ' : 'známý případ') : ''
			},
			{
				label: 'Runbook',
				reached: !!runbook,
				metric: runbook ? `${runbook.runbook_id} v${runbook.version}` : '—',
				sub: runbook ? (runbook.approved ? 'schváleno' : 'čeká na schválení') : 'po 2 vyřešených'
			},
			{
				label: 'Chatbot',
				reached: !!runbook?.approved,
				metric: runbook?.approved ? 'zná řešení' : '—',
				sub: runbook?.approved ? 'pro zákazníky' : 'až po schválení'
			}
		];
	});
	const reachedIdx = $derived(stops.reduce((m, s, i) => (s.reached ? i : m), 0));

	// ---- two bots ----
	const DEFAULT_Q = 'Nejde mi internet, modem bliká oranžově.';
	let question = $state(DEFAULT_Q);
	const internal = new AnswerState();
	const customer = new AnswerState();
	const internalKnows = $derived(!!call?.indexed);
	const customerKnows = $derived(!!runbook?.approved);
	const canFree = $derived(app.api.freeQuestions);

	function askBoth() {
		const q = question.trim();
		if (!q) return;
		const msgs = [{ role: 'user', content: q }];
		void internal.run(q, (h, s) => app.api.chat('internal', msgs, internalKnows ? 'after' : 'before', h, s));
		void customer.run(q, (h, s) => app.api.chat('customer', msgs, customerKnows ? 'after' : 'before', h, s));
	}
</script>

{#if !call}
	<div class="empty"><p>Tady uvidíte, co se stane s hovorem po jeho konci.</p></div>
{:else}
	<div class="flow">
		<div class="head">
			<h2>Co se stalo potom</h2>
			<span class="faint">Hovor <span class="mono">{call.id}</span> na cestě ke znalosti</span>
		</div>

		<div class="track" style:--n={stops.length} data-testid="flow-track">
			<div class="rail" aria-hidden="true">
				<div class="done" style:width="{(reachedIdx / Math.max(1, stops.length - 1)) * 100}%"></div>
			</div>
			<div class="token" aria-hidden="true" style:--p={reachedIdx / Math.max(1, stops.length - 1)}></div>
			<ol class="stops">
				{#each stops as s, i (s.label)}
					<li class:reached={s.reached} class:first={i === 0}>
						<span class="metric mono">{s.reached ? s.metric : '—'}</span>
						<span class="dot" aria-hidden="true"></span>
						<span class="label">{s.label}</span>
						<span class="sub">{s.sub}</span>
					</li>
				{/each}
			</ol>
		</div>

		<section class="bots">
			<form
				class="ask"
				onsubmit={(e) => {
					e.preventDefault();
					askBoth();
				}}
			>
				<input bind:value={question} readonly={!canFree} aria-label="Otázka pro oba boty" />
				<button class="btn primary" disabled={internal.busy || customer.busy}>Zeptat se obou</button>
			</form>
			<div class="pair">
				{#each [{ a: internal, title: 'Interní asistent', who: 'pro operátory', knows: internalKnows, yes: `zná hovor ${call.started.hero ?? call.id}`, no: 'hovor ještě nezná' }, { a: customer, title: 'Zákaznický chatbot', who: 'pro zákazníky', knows: customerKnows, yes: 'zná schválený runbook', no: 'čeká na schválení runbooku' }] as b (b.title)}
					<article class="bot" class:knows={b.knows}>
						<header>
							<div>
								<h3>{b.title}</h3>
								<span class="faint who">{b.who}</span>
							</div>
							<span class="state">{b.knows ? b.yes : b.no}</span>
						</header>
						<div class="out">
							{#if b.a.error}
								<p class="err">{b.a.error}</p>
							{:else if b.a.question}
								<AnswerText text={b.a.text} citations={b.a.citations} busy={b.a.busy} />
							{:else}
								<p class="faint">Položte otázku a porovnejte odpovědi.</p>
							{/if}
						</div>
					</article>
				{/each}
			</div>
		</section>
	</div>
{/if}

<style>
	.flow {
		display: flex;
		flex-direction: column;
		gap: 1.2rem;
		height: 100%;
		min-height: 0;
		padding: 1.4rem 1.6rem;
	}
	.head {
		display: flex;
		align-items: baseline;
		gap: 1.2rem;
	}
	h2 {
		margin: 0;
		font-size: 1.6rem;
		font-weight: 600;
	}
	.track {
		position: relative;
		margin-top: 0.4rem;
	}
	.rail {
		position: absolute;
		left: calc(50% / var(--n));
		right: calc(50% / var(--n));
		top: 2.55rem;
		height: 0.35rem;
		border-radius: 1rem;
		background: var(--bg-3);
	}
	.done {
		height: 100%;
		border-radius: 1rem;
		background: linear-gradient(90deg, var(--amber), var(--teal) 14%);
		transition: width 900ms var(--ease);
	}
	.token {
		position: absolute;
		top: 2.15rem;
		width: 1.15rem;
		height: 1.15rem;
		left: calc(50% / var(--n) + (100% - 100% / var(--n)) * var(--p));
		margin-left: -0.575rem;
		border-radius: 50%;
		background: var(--amber);
		box-shadow:
			0 0 0 0.35rem var(--amber-wash),
			0 0 1.2rem rgba(242, 169, 59, 0.6);
		transition: left 900ms var(--ease);
		z-index: 2;
	}
	.stops {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		grid-template-columns: repeat(var(--n), 1fr);
	}
	.stops li {
		display: flex;
		flex-direction: column;
		align-items: center;
		text-align: center;
		gap: 0.35rem;
		color: var(--ink-3);
		padding: 0 0.2rem;
	}
	.metric {
		font-size: 1.05rem;
		height: 1.5rem;
		color: var(--ink-3);
		white-space: nowrap;
	}
	.dot {
		width: 1rem;
		height: 1rem;
		border-radius: 50%;
		border: 2px solid var(--line-2);
		background: var(--bg);
		position: relative;
		z-index: 1;
		margin: 0.1rem 0 0.35rem;
	}
	.label {
		font-weight: 600;
		font-size: 0.95rem;
	}
	.sub {
		font-size: 0.72rem;
		line-height: 1.3;
		min-height: 2em;
	}
	.reached {
		color: var(--ink) !important;
	}
	.reached .metric {
		color: var(--teal-ink);
	}
	.reached .dot {
		border-color: var(--teal);
		background: var(--teal);
	}
	.reached.first .dot {
		border-color: var(--amber);
		background: var(--amber);
	}
	.reached.first .metric {
		color: var(--amber-ink);
	}
	.reached .sub {
		color: var(--ink-2);
	}
	.bots {
		flex: 1;
		min-height: 0;
		display: flex;
		flex-direction: column;
		gap: 0.9rem;
		border-top: 1px solid var(--line);
		padding-top: 1.1rem;
	}
	.ask {
		display: flex;
		gap: 0.7rem;
	}
	.ask input {
		flex: 1;
		background: var(--bg-2);
		border: 1px solid var(--line-2);
		border-radius: var(--r-s);
		padding: 0.5rem 0.9rem;
		font-size: 1.1rem;
	}
	.pair {
		flex: 1;
		min-height: 0;
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 1.2rem;
	}
	.bot {
		display: flex;
		flex-direction: column;
		min-height: 0;
		border: 1px solid var(--line);
		border-radius: var(--r-m);
		background: var(--bg-2);
		padding: 0.9rem 1.1rem;
	}
	.bot header {
		display: flex;
		justify-content: space-between;
		align-items: flex-start;
		gap: 1rem;
		margin-bottom: 0.7rem;
	}
	h3 {
		margin: 0;
		font-size: 1.15rem;
	}
	.who {
		font-size: 0.78rem;
	}
	.state {
		font-size: 0.78rem;
		padding: 0.15rem 0.6rem;
		border-radius: 1rem;
		border: 1px dashed var(--line-2);
		color: var(--ink-3);
		white-space: nowrap;
	}
	.knows .state {
		border: 1px solid var(--teal);
		color: var(--teal-ink);
		background: var(--teal-wash);
	}
	.out {
		flex: 1;
		min-height: 0;
		overflow-y: auto;
		font-size: 1.4rem;
		line-height: 1.45;
	}
	.out p {
		margin: 0;
	}
	.err {
		color: var(--amber-ink);
		font-size: 1rem;
	}
	.empty {
		display: grid;
		place-content: center;
		height: 100%;
		font-size: 1.3rem;
	}
</style>
