// Builds hand-made dev data for ZÁZNAM mode in static/dev/ (contracts v1):
// state.json, cassette-dev.jsonl, calls/<id>.json, qa_cache.json, audio/<id>.mp3|.peaks.json.
// Hero dialogues H1/H2 are written by hand; background calls are seeded-random.
// Audio is a quiet synthetic murmur (not speech), only for timing and waveform.
// Usage: node scripts/dev-data.mjs   (needs ffmpeg on PATH for mp3)

import { execFileSync } from 'node:child_process';
import { mkdirSync, writeFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = join(dirname(fileURLToPath(import.meta.url)), '..');
const OUT = join(ROOT, 'static', 'dev');
mkdirSync(join(OUT, 'calls'), { recursive: true });
mkdirSync(join(OUT, 'audio'), { recursive: true });

// ---------- seeded random ----------
let seed = 7;
function rnd() {
	seed |= 0;
	seed = (seed + 0x6d2b79f5) | 0;
	let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
	t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
	return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
}
const pick = (arr) => arr[Math.floor(rnd() * arr.length)];
function weighted(items, key = 'w') {
	const sum = items.reduce((a, b) => a + b[key], 0);
	let r = rnd() * sum;
	for (const it of items) if ((r -= it[key]) <= 0) return it;
	return items[items.length - 1];
}
function lognormal(median, sigma = 0.45) {
	const u = 1 - rnd();
	const v = rnd();
	const z = Math.sqrt(-2 * Math.log(u)) * Math.cos(2 * Math.PI * v);
	return median * Math.exp(sigma * z);
}

// ---------- world ----------
const DAY = '2026-12-15';
const BASE_TS = Date.parse(`${DAY}T12:28:00.000Z`); // 13:28 CET, recording start
const topics = [
	['vyuctovani', 'Vyúčtování a platby', 0.18, 300],
	['tarif', 'Tarif a změny služeb', 0.12, 330],
	['roaming', 'Roaming', 0.06, 280],
	['sim_esim', 'SIM a eSIM', 0.07, 260],
	['prenos_cisla', 'Přenos čísla', 0.04, 360],
	['internet_porucha', 'Domácí internet – porucha', 0.11, 380],
	['sit_pokryti', 'Mobilní síť a pokrytí', 0.08, 340],
	['tv', 'Televize', 0.06, 320],
	['zarizeni_reklamace', 'Zařízení a reklamace', 0.08, 400],
	['smlouva_vypoved', 'Smlouva a výpověď', 0.06, 420],
	['upominky_blokace', 'Upomínky a blokace', 0.08, 240],
	['ostatni', 'Ostatní', 0.06, 220]
].map(([id, label, share, aht]) => ({ id, label, share, aht_median_s: aht, w: share }));

const regions = [
	['praha', 'Hlavní město Praha', 0.127],
	['stredocesky', 'Středočeský kraj', 0.13],
	['jihocesky', 'Jihočeský kraj', 0.06],
	['plzensky', 'Plzeňský kraj', 0.055],
	['karlovarsky', 'Karlovarský kraj', 0.027],
	['ustecky', 'Ústecký kraj', 0.075],
	['liberecky', 'Liberecký kraj', 0.042],
	['kralovehradecky', 'Královéhradecký kraj', 0.051],
	['pardubicky', 'Pardubický kraj', 0.049],
	['vysocina', 'Kraj Vysočina', 0.048],
	['jihomoravsky', 'Jihomoravský kraj', 0.113],
	['olomoucky', 'Olomoucký kraj', 0.059],
	['zlinsky', 'Zlínský kraj', 0.055],
	['moravskoslezsky', 'Moravskoslezský kraj', 0.109]
].map(([id, label, weight]) => ({ id, label, weight, w: weight }));

const devices = [
	{ id: 'WX-300', label: 'Modem WX-300', kind: 'modem' },
	{ id: 'WX-200', label: 'Modem WX-200', kind: 'modem' },
	{ id: 'JB-2', label: 'Set-top box JB-2', kind: 'tv' },
	{ id: 'Fon-A5', label: 'Telefon Jiskra Fon A5', kind: 'phone' },
	{ id: 'Fon-X1', label: 'Telefon Jiskra Fon X1', kind: 'phone' },
	{ id: 'MiFi-4', label: 'Mobilní router MiFi 4', kind: 'router' }
];
const tariffs = [
	{ id: 'jiskra-neon', label: 'Neon' },
	{ id: 'jiskra-plamen', label: 'Plamen' },
	{ id: 'jiskra-zar', label: 'Žár' },
	{ id: 'jiskra-doma-100', label: 'Jiskra Doma 100' },
	{ id: 'jiskra-doma-250', label: 'Jiskra Doma 250' }
];
const agents = [
	['a01', 'Jana Kolářová', 'Jana K.', 'Domácnosti'],
	['a02', 'Martin Beneš', 'Martin B.', 'Domácnosti'],
	['a03', 'Lucie Horáková', 'Lucie H.', 'Mobil'],
	['a04', 'Ondřej Kříž', 'Ondřej K.', 'Mobil'],
	['a05', 'Petr Novotný', 'Petr N.', 'Domácnosti'],
	['a06', 'Klára Šimková', 'Klára Š.', 'Vyúčtování'],
	['a07', 'David Málek', 'David M.', 'Vyúčtování'],
	['a08', 'Eva Pokorná', 'Eva P.', 'Mobil'],
	['a09', 'Jakub Doležal', 'Jakub D.', 'Domácnosti'],
	['a10', 'Tereza Marková', 'Tereza M.', 'Vyúčtování'],
	['a11', 'Filip Urban', 'Filip U.', 'Mobil'],
	['a12', 'Hana Veselá', 'Hana V.', 'Domácnosti']
].map(([id, name, short, team]) => ({ id, name, short, team }));
const agentRef = (id) => {
	const a = agents.find((x) => x.id === id);
	return { id: a.id, name: a.name, short: a.short };
};

const qaItems = [
	{ id: 'greeting', label: 'Pozdrav a představení' },
	{ id: 'identity_check', label: 'Ověření totožnosti před detaily' },
	{ id: 'empathy', label: 'Empatie' },
	{ id: 'clear_steps', label: 'Srozumitelné kroky' },
	{ id: 'recap', label: 'Shrnutí řešení' },
	{ id: 'closing', label: 'Rozloučení' }
];

// ---------- beats (plan §10) ----------
const hm = (h, m, s = 0) => h * 3600 + m * 60 + s;
const H1_ST = hm(14, 5);
const H2_ST = hm(14, 9, 30);

// ---------- hero dialogues ----------
const H1_TURNS = [
	['agent', 'Jiskra Mobil, dobrý den, u telefonu Jana. Jak vám mohu pomoci?'],
	['customer', 'Dobrý den, od rána mi nejde internet ani televize a na modemu bliká oranžová kontrolka.'],
	['agent', 'To je mi líto, to je nepříjemné. Podíváme se na to spolu. Jaký modem doma máte?'],
	['customer', 'Takový bílý od vás, WX-300. Mám ho asi dva roky.'],
	['agent', 'Rozumím. Zkoušel jste ho už vypnout a zapnout?'],
	['customer', 'Dvakrát. Pořád to samé. Upřímně, už mě to štve, dneska pracuju z domu.'],
	['agent', 'Chápu, že to spěchá. Zkusíme to ještě jednou spolu, ať vyloučíme kabely. Vypněte ho prosím na třicet vteřin.'],
	['customer', 'Dobře, vypínám. Tak, a zase zapínám.', 9],
	['agent', 'Vidím, že máte tarif Jiskra Doma 100. Mohu ještě poprosit o vaše zákaznické číslo pro ověření?'],
	['customer', 'Jasně, 81234567. Tomáš Vrba.'],
	['agent', 'Děkuji, pane Vrbo. Jak to teď vypadá s kontrolkou?'],
	['customer', 'Pořád bliká oranžově. Nic se nezměnilo.'],
	['agent', 'Dobře, restart tedy nepomohl. Podívám se do Vzdálené správy přímo na váš modem, chvilku strpení.'],
	['customer', 'Hm, dobře.'],
	['agent', 'Tady to je. V noci se vám automaticky nainstaloval nový firmware, verze 3.2.1.', 4],
	['customer', 'To jsem vůbec nedělal. To se stalo samo?'],
	['agent', 'Ano, aktualizace jde sama. A ta vám přepnula Typ připojení na Automaticky. Vracím ho zpátky na VDSL a ukládám.'],
	['customer', 'A to stačí?'],
	['agent', 'Ještě modem restartuji na dálku. Teď sám zhasne a naběhne, potrvá to asi dvě minuty.'],
	['customer', 'Zhasl. A už se zase rozsvěcuje.', 5],
	['agent', 'Svítí už kontrolka Internet zeleně?', 3],
	['customer', 'Svítí zeleně! A televize taky jede. No konečně.'],
	['customer', 'Tak to vám moc děkuju, myslel jsem, že budu muset čekat na technika.'],
	['agent', 'Není zač. Ještě shrnu: firmware přepnul typ připojení, vrátili jsme ho na VDSL a restartovali modem.'],
	['agent', 'Kdyby kontrolka znovu blikala oranžově, zavolejte nám. Pošlu vám ještě potvrzení SMS.'],
	['customer', 'Dobře, díky moc.'],
	['agent', 'Rádo se stalo. Přeji hezký den, na slyšenou.']
];

const H2_TURNS = [
	['agent', 'Jiskra Mobil, dobrý den, Petr u telefonu. Co pro vás mohu udělat?'],
	['customer', 'Dobrý den, nejde nám internet a televize taky ne. Modem bliká oranžově a restart nepomohl.'],
	['agent', 'To mě mrzí. Nejdřív vás ověřím. Řekněte mi prosím vaše zákaznické číslo.'],
	['customer', '72451890, Marie Dvořáková. Je to ten modem WX-300 od vás.'],
	['agent', 'Děkuji. Vidím, že se vám v noci aktualizoval firmware. Ve Vzdálené správě přepínám Typ připojení zpět na VDSL a ukládám.', 2.5],
	['customer', 'Aha, takže to není nic u mě?'],
	['agent', 'Ne, nastavení změnila aktualizace. Teď modem restartuji na dálku, za dvě minuty by měl svítit zeleně.'],
	['customer', 'Dobře, počkám.'],
	['agent', 'Svítí už kontrolka Internet zeleně?', 4],
	['customer', 'Svítí. A televize jede taky. Děkuju, to bylo rychlé.'],
	['agent', 'Rádo se stalo. Shrnu to: změnili jsme typ připojení na VDSL a restartovali modem. Kdyby to znovu blikalo, zavolejte nám.'],
	['customer', 'Dobře, děkuju. Na shledanou.'],
	['agent', 'Na slyšenou, hezký den.']
];

function timeTurns(turns) {
	let t = 0.6;
	return turns.map(([speaker, text, extraGap = 0], i) => {
		const words = text.split(/\s+/).length;
		const t0 = i === 0 ? t : t + 0.45 + rnd() * 0.4 + extraGap;
		const t1 = t0 + Math.max(1.1, words * 0.37 + 0.3);
		t = t1;
		return {
			seq: i + 1,
			speaker,
			t0: +t0.toFixed(2),
			t1: +t1.toFixed(2),
			text,
			asr_ms: Math.round(260 + rnd() * 260)
		};
	});
}
const h1Segs = timeTurns(H1_TURNS);
const h2Segs = timeTurns(H2_TURNS);
const h1Dur = +(h1Segs.at(-1).t1 + 0.8).toFixed(1);
const h2Dur = +(h2Segs.at(-1).t1 + 0.8).toFixed(1);

const STEPS = [
	'Ve Vzdálené správě otevřete modem zákazníka.',
	'Přepněte Typ připojení z Automaticky na VDSL a uložte.',
	'Restartujte modem na dálku.',
	'Po dvou minutách ověřte zelenou kontrolku Internet.'
];

const h1Customer = {
	name: 'Tomáš Vrba',
	customer_no: '81234567',
	region: 'praha',
	device: 'WX-300',
	firmware: '3.2.1',
	tariff: 'jiskra-doma-100'
};
const h2Customer = {
	name: 'Marie Dvořáková',
	customer_no: '72451890',
	region: 'jihomoravsky',
	device: 'WX-300',
	firmware: '3.2.1',
	tariff: 'jiskra-doma-250'
};

const h1Analysis = {
	summary:
		'Zákazníkovi od rána nešel internet ani televize, kontrolka blikala oranžově. Restart nepomohl. Operátorka ve Vzdálené správě zjistila, že firmware 3.2.1 přepnul typ připojení na Automaticky, vrátila ho na VDSL a modem restartovala na dálku.',
	topic: 'internet_porucha',
	issue_signature: 'WX-300 po aktualizaci firmwaru bez internetu a TV, oranžová kontrolka',
	symptoms: ['nejde internet ani televize', 'bliká oranžová kontrolka', 'restart nepomohl'],
	products: ['Jiskra Doma 100', 'Modem WX-300'],
	device: 'WX-300',
	firmware: '3.2.1',
	resolved: true,
	resolution_type: 'fixed_on_call',
	resolution_steps: STEPS,
	root_cause: 'Firmware 3.2.1 přepnul Typ připojení na Automaticky.',
	sentiment: { start: -1, end: 2, turning_point_seq: 22 },
	qa: [
		{ item: 'greeting', pass: true, evidence_seq: 1 },
		{ item: 'identity_check', pass: false, evidence_seq: 9 },
		{ item: 'empathy', pass: true, evidence_seq: 7 },
		{ item: 'clear_steps', pass: true, evidence_seq: 17 },
		{ item: 'recap', pass: true, evidence_seq: 24 },
		{ item: 'closing', pass: true, evidence_seq: 27 }
	],
	next_action: 'Žádná. Vyřešeno na lince, zákazník dostane potvrzení SMS.',
	crm_note: 'WX-300, FW 3.2.1: Typ připojení přepnut z Automaticky na VDSL ve Vzdálené správě, restart na dálku, internet i TV fungují.',
	followup_sms: 'Dobrý den, internet i televize jsou opět v provozu. Kdyby kontrolka znovu blikala oranžově, zavolejte nám. Jiskra Mobil',
	pii: [
		{ seq: 10, type: 'customer_no', text: '81234567' },
		{ seq: 10, type: 'name', text: 'Tomáš Vrba' },
		{ seq: 11, type: 'name', text: 'Vrbo' }
	]
};
const h2Analysis = {
	summary:
		'Zákaznici nešel internet ani televize, modem WX-300 blikal oranžově. Operátor ověřil totožnost, podle nápovědy přepnul typ připojení na VDSL a restartoval modem na dálku. Vyřešeno za minutu a půl.',
	topic: 'internet_porucha',
	issue_signature: 'WX-300 po aktualizaci firmwaru bez internetu a TV, oranžová kontrolka',
	symptoms: ['nejde internet a televize', 'modem bliká oranžově', 'restart nepomohl'],
	products: ['Jiskra Doma 250', 'Modem WX-300'],
	device: 'WX-300',
	firmware: '3.2.1',
	resolved: true,
	resolution_type: 'fixed_on_call',
	resolution_steps: STEPS,
	root_cause: 'Aktualizace firmwaru změnila Typ připojení.',
	sentiment: { start: -1, end: 1, turning_point_seq: 10 },
	qa: [
		{ item: 'greeting', pass: true, evidence_seq: 1 },
		{ item: 'identity_check', pass: true, evidence_seq: 3 },
		{ item: 'empathy', pass: true, evidence_seq: 3 },
		{ item: 'clear_steps', pass: true, evidence_seq: 7 },
		{ item: 'recap', pass: true, evidence_seq: 11 },
		{ item: 'closing', pass: true, evidence_seq: 13 }
	],
	next_action: 'Žádná. Vyřešeno na lince.',
	crm_note: 'WX-300, FW 3.2.1: postup podle nápovědy z hovoru c-00412, Typ připojení na VDSL, restart na dálku. Funguje.',
	followup_sms: 'Dobrý den, internet je opět v provozu. Děkujeme za trpělivost. Jiskra Mobil',
	pii: [
		{ seq: 4, type: 'customer_no', text: '72451890' },
		{ seq: 4, type: 'name', text: 'Marie Dvořáková' }
	]
};

function mask(segs, pii) {
	const tags = { name: '[JMÉNO]', phone: '[TELEFON]', customer_no: '[ZÁK. ČÍSLO]', birth_date: '[DATUM NAR.]', address: '[ADRESA]', email: '[E-MAIL]' };
	return segs.map((s) => {
		let text = s.text;
		for (const p of pii.filter((x) => x.seq === s.seq)) text = text.split(p.text).join(tags[p.type]);
		const { asr_ms, ...rest } = s;
		return { ...rest, text };
	});
}

// ---------- events ----------
const events = [];
let id = 0;
function emit(wall, st, beat, type, data, call) {
	const e = { id: ++id, run: 7, ts: new Date(BASE_TS + wall).toISOString(), st: +st.toFixed(1), beat, type };
	if (call) e.call = call;
	e.data = data;
	e.wall_ms = Math.round(wall);
	events.push(e);
}

// Background calls
const completed = [];
function bgCall(tStart, topic, extra = {}) {
	const aht = Math.round(lognormal(topic.aht_median_s));
	const isNet = topic.id === 'internet_porucha' || topic.id === 'tv';
	const dev = isNet ? pick(['WX-300', 'WX-200', 'WX-200', 'JB-2']) : rnd() < 0.3 ? pick(['Fon-A5', 'Fon-X1', 'MiFi-4']) : null;
	return {
		tStart,
		st_end: tStart + aht,
		data: {
			topic: topic.id,
			cluster_id: `cl-${topic.id}-${Math.floor(rnd() * 3) + 1}`,
			resolved: rnd() < 0.78,
			aht_s: aht,
			region: weighted(regions).id,
			device: dev,
			firmware: dev === 'WX-300' ? '3.1.4' : dev === 'WX-200' ? '2.9.0' : null,
			sentiment_end: Math.round(rnd() * 3 - 1),
			incident: null,
			phase: null,
			source: 'batch',
			...extra
		}
	};
}

const DAY_FROM = hm(13, 25);
const DAY_TO = hm(15, 30);
let callNo = 0;
const bg = [];
for (let t = DAY_FROM; t < DAY_TO; ) {
	const rate = t < hm(14) ? 118 : 132; // per hour
	t += -Math.log(1 - rnd()) * (3600 / rate);
	bg.push(bgCall(Math.round(t), weighted(topics)));
}
// Incident A: from 14:03, peak ~14:40, decaying after.
const APPROVE_ST = hm(14, 24);
const H2_END_ST = H2_ST + h2Dur;
function incidentRate(t) {
	if (t < hm(14, 3)) return 0;
	const ramp = Math.min(1, (t - hm(14, 3)) / 180);
	const x = (t - hm(14, 40)) / 1100;
	return ramp * (60 + 130 * Math.exp(-x * x)) + 4; // per hour
}
for (let t = hm(14, 3); t < DAY_TO; ) {
	// Thinning: candidate arrivals at the max rate, accepted by rate(t)/max.
	t += -Math.log(1 - rnd()) * (3600 / 200);
	if (t >= DAY_TO) break;
	if (rnd() * 200 > incidentRate(t)) continue;
	// Phase by when the call ends (knowledge available to the operator).
	let phase = 'pre_fix';
	let aht = lognormal(420, 0.25);
	let endT = t + aht;
	let resolved = rnd() < 0.3;
	if (t > H2_END_ST && t < APPROVE_ST) {
		phase = 'post_hint';
		aht = lognormal(120, 0.2);
		resolved = rnd() < 0.92;
	} else if (t >= APPROVE_ST) {
		phase = 'post_runbook';
		aht = lognormal(90, 0.18);
		resolved = rnd() < 0.96;
	}
	endT = t + aht;
	// No background incident call ends before H1; none resolved before H2 (dataset rules).
	if (endT < H1_ST + h1Dur + 5) endT = H1_ST + h1Dur + 30 + rnd() * 60;
	if (resolved && endT < H2_END_ST + 5) resolved = false;
	bg.push({
		tStart: Math.round(t),
		st_end: Math.round(endT),
		data: {
			topic: 'internet_porucha',
			cluster_id: 'cl-A1',
			resolved,
			aht_s: Math.round(endT - t),
			region: rnd() < 0.42 ? pick(['praha', 'jihomoravsky']) : weighted(regions).id,
			device: 'WX-300',
			firmware: rnd() < 0.96 ? '3.2.1' : '3.1.4',
			sentiment_end: resolved ? 1 : -1,
			incident: 'A',
			phase,
			source: 'batch'
		}
	});
}
bg.sort((a, b) => a.st_end - b.st_end);
for (const c of bg) c.id = `c-${String(100 + ++callNo).padStart(5, '0')}`;

let bgIdx = 0;
let gpuT = -1;
let clusterA = { count: 0, resolved_count: 0 };
let incidentSent = false;
let runbookV = 0;
let approved = false;
let processedLive = 0;

function runbookData(v) {
	const sources = completed.filter((c) => c.data.cluster_id === 'cl-A1' && c.data.resolved).map((c) => c.id);
	const s = (n) => ['c-00412', 'c-00431', ...sources.filter((x) => x !== 'c-00412' && x !== 'c-00431')].slice(0, n);
	return {
		runbook_id: 'RB-1',
		version: v,
		cluster_id: 'cl-A1',
		title: 'WX-300 bez internetu po firmwaru 3.2.1',
		applies_when: ['Modem WX-300 s firmwarem 3.2.1', 'Bliká oranžová kontrolka Internet', 'Restart modemu nepomohl'],
		steps: [
			{ text: 'Ve Vzdálené správě otevřete modem zákazníka a ověřte firmware 3.2.1.', sources: s(2) },
			{ text: 'Přepněte Typ připojení z Automaticky na VDSL a uložte.', sources: s(v > 1 ? 4 : 2) },
			{ text: 'Restartujte modem na dálku.', sources: s(v > 1 ? 3 : 1) },
			{ text: 'Po dvou minutách ověřte se zákazníkem zelenou kontrolku Internet.', sources: s(2) }
		],
		verify: 'Kontrolka Internet svítí zeleně a televize naběhne.',
		escalate_when: 'Kontrolka po restartu dál bliká oranžově nebo firmware není 3.2.1.',
		customer_message:
			'Pokud vám po noční aktualizaci modemu WX-300 bliká oranžová kontrolka, zavolejte nám. Jedno nastavení opravíme na dálku během pár minut.'
	};
}

function emitBackground(wall, st, beat) {
	while (bgIdx < bg.length && bg[bgIdx].st_end <= st) {
		const c = bg[bgIdx++];
		if (c.st_end < hm(13, 30)) continue;
		emit(wall, st, beat, 'call.completed', { ...c.data, st_end: c.st_end }, c.id);
		completed.push(c);
		if (c.data.cluster_id === 'cl-A1') {
			clusterA.count++;
			if (c.data.resolved) clusterA.resolved_count++;
			if (clusterA.count > 0)
				emit(wall + 1, st, beat, 'cluster.updated', {
					cluster_id: 'cl-A1',
					label: 'WX-300 bez internetu po firmwaru 3.2.1',
					count: clusterA.count,
					resolved_count: clusterA.resolved_count,
					status: 'emerging'
				});
		}
	}
	// Incident detection: ≥5 calls in last 30 min, after the cluster exists.
	const recent = completed.filter((c) => c.data.cluster_id === 'cl-A1' && c.st_end > st - 1800).length;
	if (!incidentSent && clusterA.count >= 5 && recent >= 5 && st > H2_END_ST) {
		incidentSent = true;
		const inc = completed.filter((c) => c.data.cluster_id === 'cl-A1');
		const fw = inc.filter((c) => c.data.firmware === '3.2.1').length / inc.length;
		const regCount = {};
		for (const c of inc) regCount[c.data.region] = (regCount[c.data.region] ?? 0) + 1;
		const topRegions = Object.entries(regCount)
			.sort((a, b) => b[1] - a[1])
			.slice(0, 3)
			.map(([r]) => r);
		emit(wall + 2, st, beat, 'incident.detected', {
			incident_id: 'inc-1',
			cluster_id: 'cl-A1',
			title: 'Modemy WX-300 bez internetu',
			explanation: `Od 14:03 volalo ${inc.length} zákazníků s modemem WX-300. ${Math.round(fw * 100)} % z nich má firmware 3.2.1 z noční aktualizace. Obvyklý postup s restartem nepomáhá.`,
			affected: {
				device: 'WX-300',
				firmware: '3.2.1',
				regions: topRegions,
				device_share: 1.0,
				firmware_share: +fw.toFixed(2)
			},
			first_seen_st: hm(14, 3),
			count: inc.length
		});
	}
	if (runbookV === 1 && clusterA.resolved_count >= 5) {
		runbookV = 2;
		emit(wall + 3, st, beat, 'pipeline.stage', { stage: 'runbook', status: 'start', ms: 0, tokens_in: 0, tokens_out: 0 });
		emit(wall + 2900, st, beat, 'pipeline.stage', { stage: 'runbook', status: 'done', ms: 2870, tokens_in: 3920, tokens_out: 388 });
		emit(wall + 2905, st, beat, 'runbook.drafted', runbookData(2));
	}
	if (runbookV >= 1 && incidentSent && !approved && st >= APPROVE_ST) {
		approved = true;
		emit(wall + 4, st, beat, 'runbook.approved', { runbook_id: 'RB-1', version: runbookV, by: 'publikum' });
	}
}

function gpu(wall, st, beat, load) {
	const util = Math.max(3, Math.min(99, load + (rnd() - 0.5) * 10));
	emit(wall, st, beat, 'gpu.sample', {
		util: +util.toFixed(1),
		mem_used_gb: +(40.3 + util * 0.012).toFixed(1),
		mem_total_gb: 46.0,
		power_w: Math.round(72 + util * 2.6)
	});
}

/** Fast beat: clock runs from stFrom to stTo over wallS. */
function fastBeat(beat, index, title, w0, stFrom, stTo, wallS, extra = () => {}) {
	emit(w0, stFrom, beat, 'story.beat', { index, id: beat, title, kind: 'fast', mode: 'live' });
	const speed = (stTo - stFrom) / wallS;
	for (let s = 0; s <= wallS * 4; s++) {
		const wall = w0 + 50 + s * 250;
		const st = stFrom + (s / 4) * speed;
		if (s % 4 === 0) emit(wall, st, beat, 'clock.tick', { st, speed });
		if (s % 8 === 0) gpu(wall + 5, st, beat, 18 + 30 * rnd());
		emitBackground(wall + 10, st, beat);
		extra(wall + 20, st, s);
	}
	return w0 + wallS * 1000 + 600;
}

function staticBeat(beat, index, title, w0, st, wallS, extra = () => {}) {
	emit(w0, st, beat, 'story.beat', { index, id: beat, title, kind: 'static', mode: 'live' });
	for (let s = 0; s < wallS; s += 2) gpu(w0 + 200 + s * 1000, st, beat, 6 + 6 * rnd());
	extra(w0, st);
	return w0 + wallS * 1000 + 400;
}

function heroBeat(beat, index, title, w0, stFrom, callId, data, segs, dur, hooks) {
	emit(w0, stFrom, beat, 'story.beat', { index, id: beat, title, kind: 'realtime', mode: 'live', call: callId });
	emitBackground(w0 + 20, stFrom, beat);
	const c0 = w0 + 500;
	emit(c0, stFrom, beat, 'call.started', data, callId);
	const timeline = [];
	for (const s of segs) timeline.push([c0 + s.t1 * 1000 + s.asr_ms, 'seg', s]);
	for (let t = 0; t <= dur + 8; t += 1) timeline.push([c0 + t * 1000, 'tick', t]);
	for (let t = 0; t <= dur + 8; t += 2) timeline.push([c0 + t * 1000 + 7, 'gpu', t]);
	for (const h of hooks.at ?? []) timeline.push([c0 + h.t * 1000, 'hook', h]);
	timeline.sort((a, b) => a[0] - b[0]);
	for (const [wall, kind, x] of timeline) {
		const st = stFrom + (wall - c0) / 1000;
		if (kind === 'seg') {
			emit(wall, st, beat, 'transcript.segment', x, callId);
			hooks.afterSeg?.(x, wall, st);
		} else if (kind === 'tick' && x <= dur + 8) emit(wall, st, beat, 'clock.tick', { st, speed: 1 });
		else if (kind === 'gpu') gpu(wall, st, beat, x > dur ? 78 : 26 + 22 * rnd());
		else if (kind === 'hook') x.fn(wall, st);
	}
	return c0;
}

function postCall(beat, callId, endWall, endSt, dur, analysis, opts) {
	let w = endWall;
	const st = (dw) => endSt + (dw - endWall) / 1000;
	emit(w, endSt, beat, 'call.ended', { duration_s: dur }, callId);
	const stage = (name, ms, tin, tout) => {
		emit(w + 10, st(w + 10), beat, 'pipeline.stage', { stage: name, status: 'start', ms: 0, tokens_in: 0, tokens_out: 0 }, callId);
		w += ms;
		emit(w + 10, st(w + 10), beat, 'pipeline.stage', { stage: name, status: 'done', ms, tokens_in: tin, tokens_out: tout }, callId);
	};
	stage('asr', opts.asrMs, 0, 0);
	stage('analysis', opts.analysisMs, opts.tin, opts.tout);
	emit(w + 15, st(w + 15), beat, 'call.analyzed', { analysis, latency_ms: opts.analysisMs }, callId);
	stage('mask', 38, 0, 0);
	stage('index', opts.indexMs, 0, 0);
	const fromEnd = w + 20 - endWall;
	emit(w + 20, st(w + 20), beat, 'rag.indexed', { chunks: opts.chunks, solution_id: `sol-${callId}`, ms_from_call_end: fromEnd }, callId);
	stage('cluster', 64, 0, 0);
	clusterA.count++;
	clusterA.resolved_count++;
	emit(w + 25, st(w + 25), beat, 'cluster.updated', {
		cluster_id: 'cl-A1',
		label: 'WX-300 bez internetu po firmwaru 3.2.1',
		count: clusterA.count,
		resolved_count: clusterA.resolved_count,
		status: 'emerging'
	});
	const done = {
		topic: 'internet_porucha',
		cluster_id: 'cl-A1',
		resolved: true,
		aht_s: Math.round(dur),
		region: opts.region,
		device: 'WX-300',
		firmware: '3.2.1',
		sentiment_end: analysis.sentiment.end,
		incident: 'A',
		phase: opts.phase,
		source: 'live',
		st_end: +endSt.toFixed(1)
	};
	emit(w + 30, st(w + 30), beat, 'call.completed', done, callId);
	completed.push({ id: callId, st_end: endSt, data: done });
	processedLive++;
	emit(w + 35, st(w + 35), beat, 'metrics.snapshot', {
		processed_live: processedLive,
		processed_batch: completed.filter((c) => c.data.source === 'batch').length,
		index_p50_ms: fromEnd,
		index_p95_ms: Math.round(fromEnd * 1.25),
		hint_p50_ms: 84
	});
	return w + 40;
}

// ----- B0 Klid -----
let w = 0;
w = fastBeat('B0', 0, 'Klid', w, hm(13, 30), hm(14, 0), 30);
// ----- B1 Hovor H1 -----
const h1Start = {
	agent: agentRef('a01'),
	customer: h1Customer,
	hero: 'H1',
	audio: { mp3: '/audio/c-00412.mp3', peaks: '/audio/c-00412.peaks.json' },
	topic_hint: null
};
let c0 = heroBeat('B1', 1, 'Hovor H1', w, H1_ST, 'c-00412', h1Start, h1Segs, h1Dur, {
	at: [
		{ t: 24, fn: (wall, st) => emit(wall, st, 'B1', 'call.live_state', { topic: 'internet_porucha', issue_signature: 'nejde internet a TV, oranžová kontrolka', sentiment: -1 }, 'c-00412') },
		{ t: 64, fn: (wall, st) => emit(wall, st, 'B1', 'call.live_state', { topic: 'internet_porucha', issue_signature: 'WX-300 bez internetu, restart nepomohl', sentiment: -1 }, 'c-00412') },
		{ t: 110, fn: (wall, st) => emit(wall, st, 'B1', 'call.live_state', { topic: 'internet_porucha', issue_signature: 'WX-300, firmware 3.2.1 přepnul typ připojení', sentiment: 0 }, 'c-00412') },
		{ t: 140, fn: (wall, st) => emit(wall, st, 'B1', 'call.live_state', { topic: 'internet_porucha', issue_signature: 'WX-300, firmware 3.2.1 přepnul typ připojení', sentiment: 2 }, 'c-00412') }
	]
});
const h1EndWall = c0 + h1Dur * 1000 + 300;
w = postCall('B1', 'c-00412', h1EndWall, H1_ST + h1Dur, h1Dur, h1Analysis, {
	asrMs: 180,
	analysisMs: 2990,
	tin: 2410,
	tout: 512,
	indexMs: 820,
	chunks: 6,
	phase: 'pre_fix',
	region: 'praha'
});
const h1EndSt = H1_ST + h1Dur;
w += 3000;
// ----- B2–B4 static -----
w = staticBeat('B2', 2, 'Zeptej se', w, h1EndSt + 5, 16, (w0, st) => {
	emit(w0 + 6000, st, 'B2', 'audience.question', { qid: 'q-1', text: 'Kdo zákazníkovi nakonec pomohl a jak dlouho to trvalo?', session: 'js-4f2a', status: 'queued' });
	emit(w0 + 9000, st, 'B2', 'audience.question', { qid: 'q-1', text: 'Kdo zákazníkovi nakonec pomohl a jak dlouho to trvalo?', session: 'js-4f2a', status: 'shown' });
});
w = staticBeat('B3', 3, 'Zhodnocení', w, h1EndSt + 5, 12);
w = staticBeat('B4', 4, 'Co se stalo potom', w, h1EndSt + 5, 12);
// ----- B5 Hovor H2 -----
const h2Start = {
	agent: agentRef('a05'),
	customer: h2Customer,
	hero: 'H2',
	audio: { mp3: '/audio/c-00431.mp3', peaks: '/audio/c-00431.peaks.json' },
	topic_hint: null
};
let customerSegs = 0;
const h2HintSeg = h2Segs.filter((s) => s.speaker === 'customer')[1];
c0 = heroBeat('B5', 5, 'Hovor H2', w, H2_ST, 'c-00431', h2Start, h2Segs, h2Dur, {
	afterSeg: (s, wall, st) => {
		if (s.speaker !== 'customer') return;
		customerSegs++;
		if (customerSegs === 2) {
			emit(wall + 84, st + 0.084, 'B5', 'assist.hint', {
				hint_id: 'h-1',
				solution_id: 'sol-c-00412',
				source: 'call',
				verified: false,
				title: 'WX-300 po aktualizaci firmwaru bez internetu a TV',
				steps: STEPS,
				source_call: 'c-00412',
				agent_name: 'Jana K.',
				age_s: Math.round(st - h1EndSt),
				score: 0.81,
				replaces: null,
				ms: 84
			}, 'c-00431');
		}
	},
	at: [
		{ t: 14, fn: (wall, st) => emit(wall, st, 'B5', 'call.live_state', { topic: 'internet_porucha', issue_signature: 'WX-300 bez internetu a TV, oranžová kontrolka', sentiment: -1 }, 'c-00431') },
		{ t: 60, fn: (wall, st) => emit(wall, st, 'B5', 'call.live_state', { topic: 'internet_porucha', issue_signature: 'WX-300 bez internetu a TV, oranžová kontrolka', sentiment: 1 }, 'c-00431') }
	]
});
void h2HintSeg;
const h2EndWall = c0 + h2Dur * 1000 + 300;
w = postCall('B5', 'c-00431', h2EndWall, H2_ST + h2Dur, h2Dur, h2Analysis, {
	asrMs: 120,
	analysisMs: 2410,
	tin: 1380,
	tout: 468,
	indexMs: 610,
	chunks: 3,
	phase: 'post_hint',
	region: 'jihomoravsky'
});
// Runbook v1 once the new cluster has 2 resolved calls.
{
	const st = H2_ST + h2Dur + (w - h2EndWall) / 1000;
	emit(w + 10, st, 'B5', 'pipeline.stage', { stage: 'runbook', status: 'start', ms: 0, tokens_in: 0, tokens_out: 0 }, 'c-00431');
	emit(w + 3200, st + 3.2, 'B5', 'pipeline.stage', { stage: 'runbook', status: 'done', ms: 3190, tokens_in: 2870, tokens_out: 356 }, 'c-00431');
	runbookV = 1;
	emit(w + 3210, st + 3.2, 'B5', 'runbook.drafted', runbookData(1));
	w += 5000;
}
// ----- B6 Vlna -----
const b6From = Math.ceil(H2_ST + h2Dur + 10);
w = fastBeat('B6', 6, 'Vlna', w, b6From, hm(14, 40), 30);
// ----- B7 Po runbooku -----
w = fastBeat('B7', 7, 'Po runbooku', w, hm(14, 40), hm(15, 30), 30, (wall, st, s) => {
	if (s % 10 === 5) emit(wall, st, 'B7', 'bot.deflected', { cluster_id: 'cl-A1', count: 1 + Math.floor(rnd() * 3) });
	if (s % 20 === 10)
		emit(wall + 1, st, 'B7', 'metrics.snapshot', {
			processed_live: processedLive,
			processed_batch: completed.filter((c) => c.data.source === 'batch').length,
			index_p50_ms: 4400,
			index_p95_ms: 5600,
			hint_p50_ms: 84
		});
});
// ----- B8 Velký obraz -----
w = staticBeat('B8', 8, 'Velký obraz', w, hm(15, 30), 10, (w0, st) => {
	emit(w0 + 500, st, 'B8', 'metrics.snapshot', {
		processed_live: processedLive,
		processed_batch: completed.filter((c) => c.data.source === 'batch').length,
		index_p50_ms: 4400,
		index_p95_ms: 5600,
		hint_p50_ms: 84
	});
});

events.sort((a, b) => a.wall_ms - b.wall_ms || a.id - b.id);
events.forEach((e, i) => (e.id = 1001 + i));
const header = { kind: 'cassette', version: 1, run: 7, created: new Date(BASE_TS).toISOString() };
writeFileSync(join(OUT, 'cassette-dev.jsonl'), [header, ...events].map((x) => JSON.stringify(x)).join('\n') + '\n');

// ---------- state.json ----------
const buckets = [];
for (let st = hm(13, 30); st < hm(15, 30); st += 300) {
	const rate = st < hm(14) ? 118 : 132;
	const p50 = (rate / 12) * (1 + 0.05 * Math.sin((st - hm(13, 30)) / 2400));
	buckets.push({ st, p10: +(p50 * 0.72).toFixed(1), p50: +p50.toFixed(1), p90: +(p50 * 1.32).toFixed(1) });
}
const beats = [
	['B0', 'Klid', 'fast', hm(13, 30), hm(14, 0), 30, null, 'Zeptej se zákaznického chatbota: Nejde mi internet, modem bliká oranžově.'],
	['B1', 'Hovor H1', 'realtime', H1_ST, null, null, 'c-00412', 'Tohle je první člověk, který to dnes vyřešil.'],
	['B2', 'Zeptej se', 'static', null, null, null, null, 'Nech publikum položit 2–3 otázky.'],
	['B3', 'Zhodnocení', 'static', null, null, null, null, 'Vyřešila to, ale totožnost ověřila pozdě.'],
	['B4', 'Co se stalo potom', 'static', null, null, null, null, 'Ukaž obě odpovědi vedle sebe.'],
	['B5', 'Hovor H2', 'realtime', H2_ST, null, null, 'c-00431', 'Petr tu poruchu nikdy neviděl.'],
	['B6', 'Vlna', 'fast', b6From, hm(14, 40), 30, null, 'Nech někoho z publika runbook schválit.'],
	['B7', 'Po runbooku', 'fast', hm(14, 40), hm(15, 30), 30, null, 'Zopakuj otázku z B0.'],
	['B8', 'Velký obraz', 'static', null, null, null, null, 'Dejte nám anonymizované nahrávky a za dva týdny to uvidíte na svých datech.']
].map(([id, title, kind, st_from, st_to, wall_s, call, note], index) => ({ index, id, title, kind, st_from, st_to, wall_s, call, note }));

const state = {
	tenant: 'jiskra',
	run: 7,
	mode: 'replay',
	brand: 'Jiskra Mobil',
	day: DAY,
	beats,
	taxonomy: {
		topics: topics.map(({ w: _w, ...t }) => t),
		qa_items: qaItems,
		regions: regions.map(({ w: _w, ...r }) => r),
		devices,
		tariffs,
		incidents: [
			{ key: 'A', topic: 'internet_porucha', label: 'WX-300 po firmwaru 3.2.1' },
			{ key: 'B', topic: 'vyuctovani', label: 'Dvojí stržení inkasa' }
		]
	},
	agents,
	baseline: {
		bucket_s: 300,
		buckets,
		topic_share: Object.fromEntries(topics.map((t) => [t.id, t.share])),
		aht_s: Object.fromEntries(topics.map((t) => [t.id, t.aht_median_s])),
		incident_aht_model_s: { pre_fix: 420, post_hint: 120, post_runbook: 90 }
	},
	measured: {
		bench: { calls_per_hour: 412, audio_s_per_gpu_s: 38.5, tokens_per_s: 2140, index_p50_ms: 4100, index_p95_ms: 5200, note: 'vývojová hodnota, ne měření' },
		hints_eval: null,
		seed_eval: null
	},
	config: { gpu_price_czk_per_hour: 55, tau_show: 0.62, join_url: null, live_questions: false },
	attribution: ['Vývojová data: ručně psaná kazeta, zvuk je syntetický šum, ne řeč.'],
	current_beat: 0
};
writeFileSync(join(OUT, 'state.json'), JSON.stringify(state, null, 1));

// ---------- calls ----------
const H1_Q = ['Jaký modem zákazník má?', 'Co nakonec problém vyřešilo?', 'Kdy operátorka ověřila totožnost?', 'Jak se měnila nálada zákazníka?'];
const H2_Q = ['Odkud Petr věděl, co dělat?', 'Jak dlouho oprava trvala?', 'Ověřil Petr totožnost zákazníka?', 'Co zákaznice dostane po hovoru?'];
function callDetail(cid, hero, agentId, customer, segs, dur, analysis, tStart, questions, latency) {
	return {
		id: cid,
		hero,
		agent: agentRef(agentId),
		customer,
		t_start: tStart,
		duration_s: dur,
		source: 'live',
		audio: { mp3: `/audio/${cid}.mp3`, peaks: `/audio/${cid}.peaks.json` },
		segments: segs.map(({ asr_ms, ...s }) => s),
		masked_segments: mask(segs, analysis.pii),
		analysis,
		analysis_latency_ms: latency,
		questions,
		cluster_id: 'cl-A1',
		solution_id: `sol-${cid}`
	};
}
writeFileSync(join(OUT, 'calls', 'c-00412.json'), JSON.stringify(callDetail('c-00412', 'H1', 'a01', h1Customer, h1Segs, h1Dur, h1Analysis, H1_ST, H1_Q, 2990), null, 1));
writeFileSync(join(OUT, 'calls', 'c-00431.json'), JSON.stringify(callDetail('c-00431', 'H2', 'a05', h2Customer, h2Segs, h2Dur, h2Analysis, H2_ST, H2_Q, 2410), null, 1));

// ---------- qa_cache.json ----------
const seg = (segs, n) => segs.find((s) => s.seq === n);
function entry(answer, citations) {
	const words = answer.match(/\S+\s*/g) ?? [];
	const ttft = 180 + Math.round(rnd() * 120);
	let t = ttft;
	const tokens = words.map((text) => ({ t_ms: (t += 28 + Math.round(rnd() * 30)), text }));
	return { tokens, citations: { items: citations }, done: { answer, ms: t + 20, ttft_ms: ttft, tokens_out: Math.round(words.length * 1.6) } };
}
const segCite = (call, segs, n) => ({ ref: `s${n}`, kind: 'segment', call, seq: n, t0: seg(segs, n).t0 });
const qa = {};
const A = (q, ans, cites) => (qa[`call:c-00412:${q}`] = entry(ans, cites.map((n) => segCite('c-00412', h1Segs, n))));
A(H1_Q[0], 'Zákazník má modem WX-300 [s4]. V noci se na něm sám nainstaloval firmware 3.2.1 [s15].', [4, 15]);
A(H1_Q[1], 'Restart modemu nepomohl [s12]. Jana ve Vzdálené správě přepnula Typ připojení z Automaticky zpět na VDSL [s17] a modem restartovala na dálku [s19]. Pak kontrolka svítila zeleně [s22].', [12, 17, 19, 22]);
A(H1_Q[2], 'Až ve třetině hovoru [s9], a to poté, co zákazníkovi sdělila jeho tarif. Zákaznické číslo zaznělo v další replice [s10].', [9, 10]);
A(H1_Q[3], 'Na začátku byl zákazník podrážděný, pracuje z domu [s6]. Po opravě se uklidnil [s22] a poděkoval [s23].', [6, 22, 23]);
const B = (q, ans, cites) => (qa[`call:c-00431:${q}`] = entry(ans, cites.map((n) => segCite('c-00431', h2Segs, n))));
B(H2_Q[0], 'Po druhé replice zákaznice dostal nápovědu z hovoru, který o dvě minuty dřív vyřešila Jana K. Podle ní přepnul Typ připojení na VDSL [s5] a restartoval modem [s7].', [5, 7]);
B(H2_Q[1], `Celý hovor trval ${Math.round(h2Dur)} vteřin. Oprava od přepnutí typu připojení [s5] po zelenou kontrolku [s10] proběhla v jeho druhé polovině.`, [5, 10]);
B(H2_Q[2], 'Ano, hned na začátku, ještě než probírali detaily služby [s3].', [3]);
B(H2_Q[3], 'V hovoru zaznělo jen shrnutí a doporučení zavolat znovu, kdyby modem blikal [s11]. SMS se v hovoru nezmínila.', [11]);
qa['all:-:Kolik hovorů dnes řešilo modem WX-300?'] = entry(
	'Dnes odpoledne řeší modem WX-300 s firmwarem 3.2.1 nový shluk hovorů. První úspěšné řešení je z hovoru [H-c-00412], druhý hovor ho převzal z nápovědy [H-c-00431].',
	[
		{ ref: 'H-c-00412', kind: 'call', call: 'c-00412', title: 'WX-300 po aktualizaci firmwaru bez internetu a TV', verified: false },
		{ ref: 'H-c-00431', kind: 'call', call: 'c-00431', title: 'WX-300 po aktualizaci firmwaru bez internetu a TV', verified: false }
	]
);
qa['all:-:Pomáhá u WX-300 restart?'] = entry(
	'Ne. V hovoru [H-c-00412] restart nepomohl, pomohla až změna Typu připojení na VDSL ve Vzdálené správě [s17].',
	[
		{ ref: 'H-c-00412', kind: 'call', call: 'c-00412', title: 'WX-300 po aktualizaci firmwaru bez internetu a TV', verified: false },
		segCite('c-00412', h1Segs, 17)
	]
);
const BOT_Q = 'Nejde mi internet, modem bliká oranžově.';
const kb07 = { ref: 'KB-07', kind: 'kb', title: 'Internet nefunguje – základní postup' };
const kb08 = { ref: 'KB-08', kind: 'kb', title: 'Kontrolky modemu a co znamenají' };
const h1Cite = { ref: 'H-c-00412', kind: 'call', call: 'c-00412', title: 'WX-300 po aktualizaci firmwaru bez internetu a TV', verified: false };
const rbCite = { ref: 'RB-1', kind: 'runbook', title: 'WX-300 bez internetu po firmwaru 3.2.1', verified: true };
qa[`bot:internal:before:${BOT_Q}`] = entry('Postupujte podle obecného postupu: ověřte kabely, restartujte modem a po pěti minutách zkontrolujte kontrolky [KB-07]. Oranžová kontrolka Internet znamená, že modem nenavázal spojení [KB-08].', [kb07, kb08]);
qa[`bot:internal:after:${BOT_Q}`] = entry('Neověřené řešení kolegy: u modemu WX-300 s firmwarem 3.2.1 přepněte ve Vzdálené správě Typ připojení na VDSL a restartujte modem na dálku [H-c-00412]. Restart samotný nepomáhá.', [h1Cite]);
qa[`bot:customer:before:${BOT_Q}`] = entry('Zkontrolujte prosím, že jsou kabely pevně zapojené, a modem na třicet vteřin vypněte. Pokud kontrolka bude dál blikat oranžově, rádi vás spojíme s operátorem [KB-07].', [kb07]);
qa[`bot:customer:after:${BOT_Q}`] = entry('Po noční aktualizaci modemu WX-300 je potřeba změnit jedno nastavení. Opravíme ho na dálku za pár minut, stačí nám zavolat nebo kliknout na Spojit s operátorem [RB-1].', [rbCite]);
writeFileSync(join(OUT, 'qa_cache.json'), JSON.stringify(qa, null, 1));

// ---------- audio: synthetic murmur + peaks ----------
function makeAudio(cid, segs, dur) {
	const SR = 16000;
	const n = Math.ceil(dur * SR);
	const ch = { agent: new Float32Array(n), customer: new Float32Array(n) };
	for (const s of segs) {
		const buf = ch[s.speaker];
		const a = Math.floor(s.t0 * SR);
		const b = Math.min(n, Math.floor(s.t1 * SR));
		let lp = 0;
		const f0 = s.speaker === 'agent' ? 210 : 130;
		const sylRate = 3.6 + rnd() * 1.2;
		const ph = rnd() * 6;
		for (let i = a; i < b; i++) {
			const t = (i - a) / SR;
			const edge = Math.min(1, t / 0.08, (b - i) / SR / 0.08);
			const syl = Math.pow(Math.abs(Math.sin(Math.PI * sylRate * t + ph)), 1.6) * (0.6 + 0.4 * Math.sin(t * 1.3 + ph));
			lp += 0.18 * (rnd() * 2 - 1 - lp);
			const voice = Math.sin(2 * Math.PI * f0 * t * (1 + 0.04 * Math.sin(t * 2.1))) * 0.35 + lp * 1.6;
			buf[i] = voice * syl * edge * 0.09;
		}
	}
	const pcm = Buffer.alloc(44 + n * 4);
	pcm.write('RIFF', 0);
	pcm.writeUInt32LE(36 + n * 4, 4);
	pcm.write('WAVEfmt ', 8);
	pcm.writeUInt32LE(16, 16);
	pcm.writeUInt16LE(1, 20);
	pcm.writeUInt16LE(2, 22);
	pcm.writeUInt32LE(SR, 24);
	pcm.writeUInt32LE(SR * 4, 28);
	pcm.writeUInt16LE(4, 32);
	pcm.writeUInt16LE(16, 34);
	pcm.write('data', 36);
	pcm.writeUInt32LE(n * 4, 40);
	for (let i = 0; i < n; i++) {
		pcm.writeInt16LE(Math.round(Math.max(-1, Math.min(1, ch.agent[i])) * 32767), 44 + i * 4);
		pcm.writeInt16LE(Math.round(Math.max(-1, Math.min(1, ch.customer[i])) * 32767), 46 + i * 4);
	}
	const tmp = join(tmpdir(), `linka-dev-${cid}.wav`);
	writeFileSync(tmp, pcm);
	try {
		execFileSync('ffmpeg', ['-y', '-loglevel', 'error', '-i', tmp, '-ac', '2', '-b:a', '48k', join(OUT, 'audio', `${cid}.mp3`)]);
	} finally {
		rmSync(tmp, { force: true });
	}
	const rate = 20;
	const win = SR / rate;
	const peaks = { rate, duration_s: dur, agent: [], customer: [] };
	let max = 1e-9;
	for (const k of ['agent', 'customer']) {
		for (let i = 0; i < n; i += win) {
			let m = 0;
			for (let j = i; j < Math.min(n, i + win); j++) m = Math.max(m, Math.abs(ch[k][j]));
			peaks[k].push(m);
			max = Math.max(max, m);
		}
	}
	for (const k of ['agent', 'customer']) peaks[k] = peaks[k].map((v) => +(v / max).toFixed(3));
	writeFileSync(join(OUT, 'audio', `${cid}.peaks.json`), JSON.stringify(peaks));
}
makeAudio('c-00412', h1Segs, h1Dur);
makeAudio('c-00431', h2Segs, h2Dur);

console.log(`events: ${events.length}, background: ${bg.length}, H1 ${h1Dur}s, H2 ${h2Dur}s, incident calls: ${bg.filter((c) => c.data.incident).length}`);
