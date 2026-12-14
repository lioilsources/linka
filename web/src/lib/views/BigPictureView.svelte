<script lang="ts">
	import type { EChartsCoreOption } from 'echarts/core';
	import { useApp } from '../ctx';
	import {
		ahtByPhase,
		benchCallsPerHour,
		benchNumber,
		czkPerCall,
		fmtClock,
		fmtDur,
		fmtMs,
		fmtNum,
		incidentStatus,
		label,
		latestRunbook,
		processed,
		spikeBucket,
		topicShares,
		volumeSeries,
		PHASES
	} from '../state/selectors';
	import Chart from '../ui/Chart.svelte';

	const app = useApp();
	const core = $derived(app.core);
	const st = $derived(app.state);
	const tax = $derived(st?.taxonomy);

	// Chart inks (mirror CSS tokens; ECharts needs literal colors).
	const C = { ink: '#ecebe6', ink2: '#b4b9c0', ink3: '#7f8690', line: '#363c45', amber: '#f2a93b', teal: '#3ec7b6', band: 'rgba(180,185,192,0.16)' };
	// Chart type follows the stage scale (root font size), never below 11 px.
	const rem = () => (typeof document === 'undefined' ? 20 : parseFloat(getComputedStyle(document.documentElement).fontSize) || 20);
	const fs = (k: number) => Math.max(11, Math.round(rem() * k));
	const axisText = { color: C.ink3, fontSize: fs(0.68), fontFamily: 'IBM Plex Mono' };

	// ---- counters ----
	const proc = $derived(processed(core));
	const kc = $derived(czkPerCall(st));
	const cph = $derived(benchCallsPerHour(st));
	const asrSpeed = $derived(benchNumber(st, 'audio_s_per_gpu_s'));
	const price = $derived(st?.config.gpu_price_czk_per_hour ?? null);

	// ---- (1) volume ----
	const series = $derived(st ? volumeSeries(core.completed, st.baseline, core.st) : []);
	const incident = $derived(core.incidents.at(-1) ?? null);
	const spike = $derived(spikeBucket(series));
	const volumeOption = $derived.by<EChartsCoreOption>(() => {
		const cats = series.map((p) => fmtClock(p.st, false));
		const bucketOf = (s: number) => {
			let k = 0;
			series.forEach((p, i) => (p.st <= s ? (k = i) : null));
			return cats[k];
		};
		return {
			grid: { left: rem() * 2, right: rem() * 0.8, top: rem() * 1.6, bottom: rem() * 1.5 },
			tooltip: {
				trigger: 'axis',
				backgroundColor: '#20242a',
				borderColor: C.line,
				textStyle: { color: C.ink, fontFamily: 'IBM Plex Sans' },
				formatter: (ps: { dataIndex: number }[]) => {
					const p = series[ps[0]?.dataIndex ?? 0];
					if (!p) return '';
					const n = Number.isFinite(p.count) ? fmtNum(p.count) : '—';
					return `${fmtClock(p.st, false)}<br/>dnes <b>${n}</b> hovorů<br/>obvykle ${fmtNum(p.p10)}–${fmtNum(p.p90)}`;
				}
			},
			xAxis: {
				type: 'category',
				data: cats,
				boundaryGap: false,
				axisLine: { lineStyle: { color: C.line } },
				axisTick: { show: false },
				// One label per two hours; 5-minute buckets would overlap.
				axisLabel: { ...axisText, interval: (_i: number, v: string) => v.endsWith(':00') && Number(v.slice(0, 2)) % 2 === 0 }
			},
			yAxis: {
				type: 'value',
				splitLine: { lineStyle: { color: C.line, type: 'dashed', opacity: 0.6 } },
				axisLabel: axisText,
				minInterval: 5
			},
			series: [
				{ type: 'line', data: series.map((p) => p.p10), stack: 'band', symbol: 'none', lineStyle: { opacity: 0 }, silent: true },
				{
					type: 'line',
					data: series.map((p) => (p.p90 ?? 0) - (p.p10 ?? 0)),
					stack: 'band',
					symbol: 'none',
					lineStyle: { opacity: 0 },
					areaStyle: { color: C.band },
					silent: true
				},
				{ type: 'line', data: series.map((p) => p.p50), symbol: 'none', lineStyle: { color: C.ink3, width: 1.5, type: 'dashed' }, silent: true },
				{
					type: 'line',
					data: series.map((p) => (Number.isFinite(p.count) ? p.count : null)),
					symbol: 'circle',
					symbolSize: 7,
					showSymbol: false,
					lineStyle: { color: C.amber, width: 3 },
					itemStyle: { color: C.amber },
					markLine: incident
						? {
								symbol: 'none',
								silent: true,
								lineStyle: { color: C.teal, type: 'solid', width: 1.5 },
								label: { color: C.teal, fontFamily: 'IBM Plex Sans', fontSize: fs(0.7), formatter: 'první hovor k incidentu', position: 'end' },
								data: [{ xAxis: bucketOf(incident.first_seen_st) }]
							}
						: undefined,
					markPoint: spike
						? {
								symbol: 'circle',
								symbolSize: 12,
								itemStyle: { color: C.amber, borderColor: '#191c21', borderWidth: 3 },
								label: { show: true, position: 'top', color: C.amber, fontFamily: 'IBM Plex Sans', fontSize: fs(0.7), formatter: 'skok' },
								data: [{ coord: [fmtClock(spike.st, false), spike.count] }]
							}
						: undefined
				}
			]
		};
	});

	// ---- (2) topics now vs normal ----
	const shares = $derived(st ? topicShares(core.completed, st.baseline, core.st).slice(0, 6) : []);
	const topicsOption = $derived.by<EChartsCoreOption>(() => {
		const rows = [...shares].reverse();
		const pct = (v: number) => `${fmtNum(v * 100)} %`;
		return {
			grid: { left: 8, right: 52, top: 4, bottom: 4, containLabel: true },
			tooltip: {
				trigger: 'axis',
				axisPointer: { type: 'shadow' },
				backgroundColor: '#20242a',
				borderColor: C.line,
				textStyle: { color: C.ink },
				formatter: (ps: { dataIndex: number }[]) => {
					const r = rows[ps[0]?.dataIndex ?? 0];
					return r ? `${label(tax?.topics, r.topic)}<br/>teď <b>${pct(r.now)}</b> (${r.count})<br/>obvykle ${pct(r.normal)}` : '';
				}
			},
			xAxis: { type: 'value', show: false, max: Math.max(0.2, ...rows.map((r) => Math.max(r.now, r.normal))) * 1.05 },
			yAxis: {
				type: 'category',
				data: rows.map((r) => label(tax?.topics, r.topic)),
				axisLine: { show: false },
				axisTick: { show: false },
				axisLabel: { color: C.ink2, fontSize: fs(0.72), fontFamily: 'IBM Plex Sans', width: rem() * 10, overflow: 'truncate' }
			},
			series: [
				{
					name: 'obvykle',
					type: 'bar',
					data: rows.map((r) => r.normal),
					barWidth: Math.max(4, rem() * 0.25),
					barGap: '30%',
					itemStyle: { color: C.ink3, borderRadius: 3 },
					silent: true
				},
				{
					name: 'teď',
					type: 'bar',
					data: rows.map((r) => r.now),
					barWidth: Math.max(8, rem() * 0.6),
					itemStyle: { color: C.amber, borderRadius: [0, 4, 4, 0] },
					label: { show: true, position: 'right', color: C.ink, fontFamily: 'IBM Plex Mono', fontSize: fs(0.65), formatter: (p: { value: number }) => pct(p.value) }
				}
			]
		};
	});

	// ---- (3) handle time before/after (modelled) ----
	const PHASE_LABEL: Record<string, string> = { pre_fix: 'před řešením', post_hint: 's nápovědou', post_runbook: 's runbookem' };
	const aht = $derived(ahtByPhase(core.completed, 'A'));
	const ahtModel = $derived(st?.baseline.incident_aht_model_s ?? {});

	// ---- (2b) incident + (4) runbook ----
	const status = $derived(incident ? incidentStatus(core, incident.cluster_id) : 'none');
	const runbook = $derived(latestRunbook(core));
	const waitingApproval = $derived(app.status.waiting === 'approval');
	const canApprove = $derived(!!runbook && !runbook.approved && (app.mode === 'live' || waitingApproval));
	let approving = $state(false);
	let approveError = $state<string | null>(null);
	async function approve() {
		if (!runbook) return;
		approving = true;
		approveError = null;
		try {
			await app.approveRunbook(runbook.runbook_id);
		} catch (e) {
			approveError = e instanceof Error ? e.message : String(e);
		} finally {
			approving = false;
		}
	}
	const STATUS_STEPS = [
		{ id: 'colleague', label: 'Řešení kolegy' },
		{ id: 'drafted', label: 'Runbook ke schválení' },
		{ id: 'published', label: 'Publikováno' }
	];
	const statusIdx = $derived(STATUS_STEPS.findIndex((s) => s.id === status));
	const regions = $derived(incident ? incident.affected.regions.map((r) => label(tax?.regions, r)).join(', ') : '');
</script>

<div class="dash">
	<div class="counters">
		<div class="ctr">
			<span class="k">Zpracováno hovorů</span>
			<span class="v mono" data-testid="processed">{fmtNum(proc.live + proc.batch)}</span>
			<span class="s">{fmtNum(proc.live)} živě, {fmtNum(proc.batch)} z dávky</span>
		</div>
		<div class="ctr">
			<span class="k">Od konce hovoru do indexu</span>
			<span class="v mono">{fmtMs(core.metrics?.index_p50_ms)}</span>
			<span class="s">medián{#if core.metrics}, p95 {fmtMs(core.metrics.index_p95_ms)}{/if}</span>
		</div>
		<div class="ctr">
			<span class="k">Nápověda do</span>
			<span class="v mono">{fmtMs(core.metrics?.hint_p50_ms)}</span>
			<span class="s">medián od repliky</span>
		</div>
		<div class="ctr">
			<!-- The demo barely loads the GPU, so show measured speech-to-text speed instead of live utilisation. -->
			<span class="k">Přepis řeči</span>
			<span class="v mono">{asrSpeed != null ? `${fmtNum(asrSpeed)}×` : '—'}</span>
			<span class="s">{asrSpeed != null ? 'rychleji než hovor, jedna karta' : 'zatím neměřeno'}</span>
		</div>
		<div class="ctr cost">
			<span class="k">Cena za hovor</span>
			<span class="v mono" data-testid="czk-per-call">{kc != null ? `${fmtNum(kc, 2)} Kč` : '—'}</span>
			<span class="s">{kc != null ? `${fmtNum(price)} Kč/h karty ÷ ${fmtNum(cph)} hovorů/h` : 'zatím neměřeno'}</span>
		</div>
	</div>

	<section class="panel vol">
		<header>
			<h3 class="panel-title">Hovory po pěti minutách</h3>
			<div class="legend">
				<span><i class="sw today"></i>dnes</span>
				<span><i class="sw band"></i>obvyklé pásmo</span>
			</div>
		</header>
		<div class="plot"><Chart option={volumeOption} label="Počet hovorů dnes proti obvyklému pásmu" /></div>
	</section>

	<section class="panel topics">
		<header>
			<h3 class="panel-title">Proč teď volají</h3>
			<div class="legend">
				<span><i class="sw today"></i>posledních 30 min</span>
				<span><i class="sw norm"></i>obvykle</span>
			</div>
		</header>
		<div class="plot"><Chart option={topicsOption} label="Témata hovorů teď proti obvyklému podílu" /></div>
	</section>

	<section class="panel aht">
		<header>
			<h3 class="panel-title">Délka hovoru k incidentu</h3>
			<span class="model">modelový dopad</span>
		</header>
		{#if !incident}
			<p class="faint calm-note">Ukáže se, až vznikne nový případ.</p>
		{:else}
		<ul class="bars">
			{#each PHASES as p (p)}
				{@const v = aht[p].mean ?? ahtModel[p] ?? null}
				{@const max = Math.max(1, ...PHASES.map((q) => aht[q].mean ?? ahtModel[q] ?? 0))}
				<li>
					<span class="pl">{PHASE_LABEL[p]}</span>
					<span class="track"><span class="fill" class:first={p === 'pre_fix'} style:width="{v ? (v / max) * 100 : 0}%"></span></span>
					<span class="pv mono">{v ? fmtDur(v) : '—'}</span>
					<span class="pn faint">{aht[p].n ? `${aht[p].n} hovorů` : 'model'}</span>
				</li>
			{/each}
		</ul>
		{/if}
	</section>

	<section class="panel incident" class:calm-card={!incident} data-testid="incident-card">
		{#if incident}
			<div class="inc-head">
				<span class="flag">Nový případ</span>
				<span class="faint mono">od {fmtClock(incident.first_seen_st, false)}</span>
			</div>
			<h3>{incident.title}</h3>
			<p class="expl">{incident.explanation}</p>
			<dl>
				<dt>Zařízení</dt>
				<dd>{incident.affected.device ?? '—'}{#if incident.affected.firmware}, FW {incident.affected.firmware}{/if}</dd>
				<dt>Hovorů dosud</dt>
				<dd class="mono">{fmtNum(core.clusters[incident.cluster_id]?.count ?? incident.count)}</dd>
				<dt>Nejvíc</dt>
				<dd>{regions}</dd>
			</dl>
			<ol class="status" aria-label="Stav řešení">
				{#each STATUS_STEPS as s, i (s.id)}
					<li class:done={i <= statusIdx} class:now={i === statusIdx}>{s.label}</li>
				{/each}
			</ol>
		{:else}
			<div class="calm">
				<h3>Žádný nový případ</h3>
				<p class="faint">Témata odpovídají obvyklému stavu.</p>
			</div>
		{/if}
	</section>

	<section class="panel rb" data-testid="runbook-panel">
		{#if runbook}
			<header>
				<h3 class="panel-title">Runbook {runbook.runbook_id} <span class="faint mono">v{runbook.version}</span></h3>
				{#if runbook.approved}
					<span class="ok" data-testid="runbook-approved">Schváleno · {runbook.approved.by}</span>
				{:else}
					<button class="btn primary" disabled={!canApprove || approving} onclick={approve} data-testid="approve">Schválit</button>
				{/if}
			</header>
			<div class="rb-title">{runbook.title}</div>
			<ol class="steps">
				{#each runbook.steps as s, i (i)}
					<li>
						<span>{s.text}</span>
						<span class="src">
							{#each s.sources.slice(0, 3) as c (c)}<span class="ref">{c}</span>{/each}{#if s.sources.length > 3}<span class="faint more">+{s.sources.length - 3}</span>{/if}
						</span>
					</li>
				{/each}
			</ol>
			<div class="verify"><span class="faint">Ověření</span> {runbook.verify}</div>
			{#if !runbook.approved && !canApprove}<div class="faint note">Schválení přijde v průběhu záznamu.</div>{/if}
			{#if approveError}<div class="err">{approveError}</div>{/if}
		{:else}
			<div class="calm">
				<h3 class="panel-title">Runbook</h3>
				<p class="faint">Vznikne, jakmile nový případ vyřeší první hovor.</p>
			</div>
		{/if}
	</section>
</div>

<style>
	.dash {
		display: grid;
		grid-template-columns: 1fr 1fr 27rem;
		grid-template-rows: auto 1.05fr 1fr;
		grid-template-areas:
			'ctr ctr ctr'
			'vol vol inc'
			'top aht rb';
		gap: 1rem;
		height: 100%;
		min-height: 0;
		padding: 1.1rem 1.6rem;
	}
	.counters {
		grid-area: ctr;
		display: grid;
		grid-template-columns: repeat(5, 1fr);
		border-bottom: 1px solid var(--line);
		padding-bottom: 0.8rem;
	}
	.ctr {
		display: flex;
		flex-direction: column;
		padding: 0 1rem;
		border-left: 1px solid var(--line);
	}
	.ctr:first-child {
		border-left: 0;
		padding-left: 0;
	}
	.ctr .k {
		font-size: 0.78rem;
		color: var(--ink-3);
	}
	.ctr .v {
		font-size: 1.9rem;
		font-weight: 500;
		line-height: 1.2;
	}
	.ctr .s {
		font-size: 0.7rem;
		color: var(--ink-3);
	}
	.cost .v {
		color: var(--teal-ink);
	}
	.panel {
		padding: 0.8rem 1rem;
		display: flex;
		flex-direction: column;
		min-height: 0;
		min-width: 0;
	}
	.panel header {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 0.8rem;
		margin-bottom: 0.3rem;
	}
	.plot {
		flex: 1;
		min-height: 0;
	}
	.vol {
		grid-area: vol;
	}
	.topics {
		grid-area: top;
	}
	.aht {
		grid-area: aht;
	}
	.incident {
		grid-area: inc;
	}
	.rb {
		grid-area: rb;
	}
	.legend {
		display: flex;
		gap: 1rem;
		font-size: 0.72rem;
		color: var(--ink-2);
	}
	.sw {
		display: inline-block;
		width: 0.9rem;
		height: 0.5rem;
		border-radius: 2px;
		margin-right: 0.35rem;
		vertical-align: 0.05rem;
	}
	.sw.today {
		background: var(--amber);
	}
	.sw.band {
		background: rgba(180, 185, 192, 0.3);
	}
	.sw.norm {
		background: var(--ink-3);
		height: 0.25rem;
	}
	.model {
		font-size: 0.72rem;
		border: 1px dashed var(--ink-3);
		color: var(--ink-2);
		border-radius: 1rem;
		padding: 0.05rem 0.55rem;
	}
	.bars {
		list-style: none;
		margin: auto 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: 0.9rem;
	}
	.bars li {
		display: grid;
		grid-template-columns: 7.5rem 1fr 3.2rem;
		grid-template-rows: auto auto;
		align-items: center;
		column-gap: 0.7rem;
	}
	.pl {
		font-size: 0.85rem;
		color: var(--ink-2);
	}
	.track {
		height: 0.75rem;
		background: var(--bg-3);
		border-radius: 0 4px 4px 0;
	}
	.fill {
		display: block;
		height: 100%;
		background: var(--teal);
		border-radius: 0 4px 4px 0;
		transition: width 600ms var(--ease);
	}
	.fill.first {
		background: var(--ink-3);
	}
	.pv {
		font-size: 1.05rem;
		text-align: right;
	}
	.pn {
		grid-column: 2;
		font-size: 0.65rem;
	}
	.incident {
		gap: 0.5rem;
		border-color: rgba(242, 169, 59, 0.5);
	}
	.incident.calm-card {
		border-color: var(--line);
	}
	.inc-head {
		display: flex;
		justify-content: space-between;
		font-size: 0.78rem;
	}
	.flag {
		color: var(--amber-ink);
		font-weight: 600;
	}
	.incident h3 {
		margin: 0;
		font-size: 1.35rem;
		line-height: 1.2;
	}
	.expl {
		margin: 0;
		font-size: 0.9rem;
		color: var(--ink);
		line-height: 1.4;
	}
	dl {
		display: grid;
		grid-template-columns: auto 1fr;
		gap: 0.2rem 0.8rem;
		margin: 0;
		font-size: 0.82rem;
	}
	dt {
		color: var(--ink-3);
	}
	dd {
		margin: 0;
	}
	.status {
		list-style: none;
		margin: auto 0 0;
		padding: 0.6rem 0 0;
		display: grid;
		grid-template-columns: repeat(3, 1fr);
		gap: 0.3rem;
		font-size: 0.72rem;
		color: var(--ink-3);
		border-top: 1px solid var(--line);
	}
	.status li {
		border-top: 3px solid var(--bg-3);
		padding-top: 0.35rem;
	}
	.status li.done {
		border-top-color: var(--teal);
		color: var(--ink-2);
	}
	.status li.now {
		color: var(--teal-ink);
		font-weight: 600;
	}
	.rb-title {
		font-weight: 600;
		font-size: 0.95rem;
	}
	.steps {
		margin: 0.4rem 0;
		padding-left: 1.7rem;
		display: flex;
		flex-direction: column;
		gap: 0.35rem;
		font-size: 0.82rem;
		overflow-y: auto;
		min-height: 0;
	}
	.steps li::marker {
		color: var(--teal);
		font-family: var(--mono);
	}
	.steps li > span:first-child {
		display: block;
	}
	.src .ref {
		font-size: 0.62rem;
		margin: 0.15rem 0.25rem 0 0;
	}
	.more {
		font-size: 0.65rem;
	}
	.verify {
		font-size: 0.78rem;
		margin-top: auto;
	}
	.ok {
		font-size: 0.8rem;
		color: var(--teal-ink);
		background: var(--teal-wash);
		border: 1px solid var(--teal);
		border-radius: 1rem;
		padding: 0.1rem 0.7rem;
		font-weight: 600;
	}
	.note {
		font-size: 0.72rem;
		margin-top: 0.3rem;
	}
	.err {
		color: var(--amber-ink);
		font-size: 0.8rem;
	}
	.calm h3 {
		margin: 0 0 0.3rem;
		font-size: 1.1rem;
	}
	.calm-note {
		margin: auto 0;
		font-size: 0.85rem;
	}
	.calm p {
		margin: 0;
		font-size: 0.85rem;
	}
</style>
