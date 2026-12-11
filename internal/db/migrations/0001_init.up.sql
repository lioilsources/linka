-- Linka schema v1 (plan §5.6). Every table has tenant_id; scenario data has run_id,
-- the base (history, KB, known clusters, historical solutions) has run_id = 0.
CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE tenants (
    id         text PRIMARY KEY,
    name       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE runs (
    tenant_id  text NOT NULL REFERENCES tenants(id),
    id         bigint NOT NULL,
    started_at timestamptz NOT NULL DEFAULT now(),
    deleted    boolean NOT NULL DEFAULT false,
    PRIMARY KEY (tenant_id, id)
);

CREATE TABLE agents (
    tenant_id text NOT NULL,
    id        text NOT NULL,
    name      text NOT NULL,
    short     text NOT NULL,
    team      text NOT NULL DEFAULT '',
    voice_id  text NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, id)
);

CREATE TABLE taxonomy (
    tenant_id text PRIMARY KEY,
    body      jsonb NOT NULL
);

CREATE TABLE calls (
    tenant_id       text NOT NULL,
    run_id          bigint NOT NULL,
    id              text NOT NULL,
    date            date,
    t_start         integer NOT NULL DEFAULT 0,
    duration_s      real NOT NULL DEFAULT 0,
    agent_id        text,
    topic           text,
    region          text,
    device          text,
    firmware        text,
    tariff          text,
    resolved        boolean,
    resolution_type text,
    incident        text,
    phase           text,
    kind            text NOT NULL,          -- history | seed | day | live
    source          text NOT NULL DEFAULT 'batch', -- live | batch
    hero            text,
    customer        jsonb,
    truth           jsonb,
    questions       jsonb,
    cluster_id      text,
    has_audio       boolean NOT NULL DEFAULT false,
    st_end          real,
    sentiment_end   integer,
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, run_id, id)
);
CREATE INDEX calls_kind_idx ON calls (tenant_id, kind, date);
CREATE INDEX calls_cluster_idx ON calls (tenant_id, run_id, cluster_id);

CREATE TABLE segments (
    tenant_id   text NOT NULL,
    run_id      bigint NOT NULL,
    call_id     text NOT NULL,
    seq         integer NOT NULL,
    speaker     text NOT NULL,
    t0          real NOT NULL,
    t1          real NOT NULL,
    text        text NOT NULL,
    masked_text text,
    asr_ms      integer NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, run_id, call_id, seq)
);

CREATE TABLE analyses (
    tenant_id  text NOT NULL,
    run_id     bigint NOT NULL,
    call_id    text NOT NULL,
    body       jsonb NOT NULL,
    latency_ms integer NOT NULL DEFAULT 0,
    tokens_in  integer NOT NULL DEFAULT 0,
    tokens_out integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, run_id, call_id)
);

CREATE TABLE call_chunks (
    id         bigserial PRIMARY KEY,
    tenant_id  text NOT NULL,
    run_id     bigint NOT NULL,
    call_id    text NOT NULL,
    kind       text NOT NULL,              -- summary | window
    seq_from   integer,
    seq_to     integer,
    text       text NOT NULL,              -- masked text only
    st         real NOT NULL DEFAULT 0,    -- scenario time the call ended (negative = history)
    embedding  vector(1024) NOT NULL
);
CREATE INDEX call_chunks_run_idx ON call_chunks (tenant_id, run_id);

CREATE TABLE solutions (
    tenant_id       text NOT NULL,
    run_id          bigint NOT NULL,
    id              text NOT NULL,
    source_type     text NOT NULL,         -- call | runbook | kb
    source_id       text NOT NULL,
    title           text NOT NULL DEFAULT '',
    issue_signature text NOT NULL DEFAULT '',
    symptoms        text[] NOT NULL DEFAULT '{}',
    steps           jsonb NOT NULL DEFAULT '[]',
    agent_name      text,
    resolved_at     timestamptz,
    resolved_st     real NOT NULL DEFAULT 0,
    handle_time_s   integer,
    cluster_id      text,
    cluster_key     text,                  -- ground truth (eval only)
    verified        boolean NOT NULL DEFAULT false,
    public          boolean NOT NULL DEFAULT false,
    embedding       vector(1024) NOT NULL,
    PRIMARY KEY (tenant_id, run_id, id)
);

CREATE TABLE clusters (
    tenant_id      text NOT NULL,
    run_id         bigint NOT NULL,
    id             text NOT NULL,
    label          text NOT NULL,
    status         text NOT NULL,          -- known | emerging
    cluster_key    text,
    centroid       vector(1024) NOT NULL,
    n_centroid     integer NOT NULL DEFAULT 1,
    count          integer NOT NULL DEFAULT 0,
    resolved_count integer NOT NULL DEFAULT 0,
    created_st     real,
    incident_id    text,
    PRIMARY KEY (tenant_id, run_id, id)
);

CREATE TABLE runbooks (
    tenant_id   text NOT NULL,
    run_id      bigint NOT NULL,
    id          text NOT NULL,
    version     integer NOT NULL,
    cluster_id  text NOT NULL,
    body        jsonb NOT NULL,
    approved_by text,
    approved_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, run_id, id, version)
);

CREATE TABLE kb_docs (
    tenant_id    text NOT NULL,
    run_id       bigint NOT NULL,
    id           text NOT NULL,
    title        text NOT NULL,
    topic        text,
    audience     text NOT NULL,            -- internal | public
    cluster_keys text[] NOT NULL DEFAULT '{}',
    steps        jsonb NOT NULL DEFAULT '[]',
    body         text NOT NULL,
    PRIMARY KEY (tenant_id, run_id, id)
);

CREATE TABLE kb_chunks (
    id        bigserial PRIMARY KEY,
    tenant_id text NOT NULL,
    run_id    bigint NOT NULL,
    doc_id    text NOT NULL,              -- KB-07 | RB-1
    audience  text NOT NULL,
    title     text NOT NULL,
    text      text NOT NULL,
    st        real NOT NULL DEFAULT 0,
    embedding vector(1024) NOT NULL
);
CREATE INDEX kb_chunks_run_idx ON kb_chunks (tenant_id, run_id);

CREATE TABLE events (
    id        bigint PRIMARY KEY,
    tenant_id text NOT NULL,
    run_id    bigint NOT NULL,
    ts        timestamptz NOT NULL,
    st        double precision NOT NULL,
    beat      text NOT NULL,
    type      text NOT NULL,
    call_id   text,
    data      jsonb NOT NULL
);
CREATE INDEX events_run_idx ON events (tenant_id, run_id, id);

CREATE TABLE qa_log (
    id         bigserial PRIMARY KEY,
    tenant_id  text NOT NULL,
    run_id     bigint NOT NULL,
    kind       text NOT NULL,             -- ask | chat:internal | chat:customer
    call_id    text,
    question   text NOT NULL,
    answer     text NOT NULL,
    citations  jsonb NOT NULL DEFAULT '[]',
    ms         integer NOT NULL DEFAULT 0,
    ttft_ms    integer NOT NULL DEFAULT 0,
    tokens_out integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Day D template (plan §7.0 step 4): background calls analysed and embedded ahead of time,
-- "completed" into the current run by the scenario clock.
CREATE TABLE day_template (
    tenant_id     text NOT NULL,
    call_id       text NOT NULL,
    st_end        real NOT NULL,
    call          jsonb NOT NULL,
    analysis      jsonb NOT NULL,
    latency_ms    integer NOT NULL DEFAULT 0,
    tokens_in     integer NOT NULL DEFAULT 0,
    tokens_out    integer NOT NULL DEFAULT 0,
    segments      jsonb NOT NULL,          -- [{seq,speaker,t0,t1,text,masked_text}]
    sig_embedding vector(1024) NOT NULL,   -- issue_signature (cluster step)
    sol_embedding vector(1024),            -- solution text, when resolved with steps
    PRIMARY KEY (tenant_id, call_id)
);

CREATE TABLE day_template_chunks (
    tenant_id text NOT NULL,
    call_id   text NOT NULL,
    kind      text NOT NULL,
    seq_from  integer,
    seq_to    integer,
    text      text NOT NULL,
    embedding vector(1024) NOT NULL
);
CREATE INDEX day_template_chunks_idx ON day_template_chunks (tenant_id, call_id);
