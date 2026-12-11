<script lang="ts">
	import type { Analysis, AppStateJson, SegmentData } from '../types';
	import { fmtMs, label } from '../state/selectors';
	import SentimentCurve from './SentimentCurve.svelte';

	let {
		analysis,
		state,
		segments,
		latencyMs = null,
		onevidence,
		dense = false
	}: {
		analysis: Analysis;
		state: AppStateJson | null;
		segments: SegmentData[];
		latencyMs?: number | null;
		onevidence?: (seq: number) => void;
		dense?: boolean;
	} = $props();

	const RES: Record<string, string> = {
		fixed_on_call: 'Vyřešeno na lince',
		escalated: 'Eskalováno',
		callback: 'Zpětné volání',
		unresolved: 'Nevyřešeno',
		info_only: 'Jen informace'
	};
	const qaLabel = (id: string) => label(state?.taxonomy.qa_items, id);
	const segText = (seq: number | null) => (seq == null ? null : segments.find((s) => s.seq === seq)?.text ?? null);
	const failed = $derived(analysis.qa.filter((q) => !q.pass).length);
</script>

<div class="review" class:dense>
	<section class="sum">
		<div class="tags">
			<span class="tag">{label(state?.taxonomy.topics, analysis.topic)}</span>
			<span class="tag" class:ok={analysis.resolved}>{RES[analysis.resolution_type] ?? analysis.resolution_type}</span>
			{#if latencyMs}<span class="faint mono lat">analýza za {fmtMs(latencyMs)}</span>{/if}
		</div>
		<p class="summary">{analysis.summary}</p>
		<div class="sig"><span class="faint">Problém</span> {analysis.issue_signature}</div>
		<div class="mood">
			<div class="k">Nálada zákazníka</div>
			<SentimentCurve segCount={segments.length} sentiment={analysis.sentiment} onpick={onevidence} />
		</div>
	</section>

	<section class="qa" aria-label="Kontrola kvality">
		<div class="k">Kontrola kvality <span class="faint">{6 - failed} z 6</span></div>
		<ul>
			{#each analysis.qa as q (q.item)}
				<li class:fail={!q.pass}>
					<span class="mark" aria-label={q.pass ? 'splněno' : 'nesplněno'}>{q.pass ? '✓' : '✕'}</span>
					<div class="body">
						<div class="item">{qaLabel(q.item)}</div>
						{#if q.evidence_seq != null}
							<button class="ev" onclick={() => onevidence?.(q.evidence_seq!)}>
								<span class="ref">s{q.evidence_seq}</span>
								<span class="quote">{segText(q.evidence_seq) ?? ''}</span>
							</button>
						{/if}
					</div>
				</li>
			{/each}
		</ul>
	</section>

	<section class="out">
		<div class="block">
			<div class="k">Další krok</div>
			<p>{analysis.next_action}</p>
		</div>
		<div class="block">
			<div class="k">Poznámka do CRM</div>
			<p class="crm mono">{analysis.crm_note}</p>
		</div>
		{#if analysis.followup_sms}
			<div class="block">
				<div class="k">Návrh SMS</div>
				<div class="sms">{analysis.followup_sms}<span class="len mono">{analysis.followup_sms.length}/160</span></div>
			</div>
		{/if}
	</section>
</div>

<style>
	.review {
		display: grid;
		grid-template-columns: 1.15fr 1fr 0.9fr;
		gap: 1.6rem;
		min-height: 0;
		height: 100%;
	}
	section {
		min-height: 0;
		display: flex;
		flex-direction: column;
		gap: 0.9rem;
	}
	.k {
		font-size: 0.8rem;
		color: var(--ink-3);
		font-weight: 500;
	}
	.tags {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
		align-items: center;
	}
	.tag {
		font-size: 0.8rem;
		padding: 0.15rem 0.6rem;
		border-radius: 0.3rem;
		background: var(--bg-3);
		color: var(--ink-2);
	}
	.tag.ok {
		color: var(--teal-ink);
		background: var(--teal-wash);
	}
	.lat {
		font-size: 0.7rem;
	}
	.summary {
		font-size: 1.3rem;
		line-height: 1.4;
		margin: 0;
		max-width: 34em;
	}
	.sig {
		font-size: 0.9rem;
	}
	.mood {
		margin-top: auto;
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
	}
	li {
		display: grid;
		grid-template-columns: 1.8rem 1fr;
		gap: 0.6rem;
		padding: 0.55rem 0.6rem;
		border-radius: var(--r-s);
	}
	.mark {
		width: 1.6rem;
		height: 1.6rem;
		border-radius: 50%;
		display: grid;
		place-items: center;
		background: var(--bg-3);
		color: var(--ink-2);
		font-size: 0.85rem;
	}
	.item {
		font-weight: 500;
	}
	li.fail {
		background: var(--red-wash);
		box-shadow: inset 3px 0 0 var(--red);
	}
	li.fail .mark {
		background: var(--red);
		color: #2b0707;
		font-weight: 700;
	}
	li.fail .item {
		color: #ffb4b4;
	}
	.ev {
		display: flex;
		gap: 0.4rem;
		align-items: baseline;
		background: none;
		border: 0;
		padding: 0.15rem 0 0;
		text-align: left;
		color: var(--ink-2);
		font-size: 0.8rem;
		min-width: 0;
	}
	.ev .ref {
		flex: none;
	}
	.quote {
		overflow: hidden;
		text-overflow: ellipsis;
		display: -webkit-box;
		-webkit-line-clamp: 1;
		line-clamp: 1;
		-webkit-box-orient: vertical;
	}
	.ev:hover .quote {
		color: var(--ink);
	}
	.block p {
		margin: 0.25rem 0 0;
		font-size: 0.95rem;
	}
	.crm {
		font-size: 0.8rem !important;
		color: var(--ink-2);
		background: var(--bg-3);
		padding: 0.6rem 0.7rem;
		border-radius: var(--r-s);
	}
	.sms {
		position: relative;
		margin-top: 0.35rem;
		background: #2f6f66;
		color: #eafffb;
		padding: 0.7rem 0.9rem 1.3rem;
		border-radius: 1rem 1rem 1rem 0.25rem;
		font-size: 0.9rem;
		max-width: 22rem;
	}
	.len {
		position: absolute;
		right: 0.7rem;
		bottom: 0.3rem;
		font-size: 0.6rem;
		opacity: 0.7;
	}
	.dense .summary {
		font-size: 1.05rem;
	}
	.dense {
		gap: 1.2rem;
	}
</style>
