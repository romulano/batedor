-- F2 — LLM via alfred: política de roteamento (versionada), cache, diário e tickets.

CREATE TABLE politica_llm (
    id         INTEGER PRIMARY KEY,
    conteudo   TEXT NOT NULL,          -- JSON validado (llm.Politica)
    autor      TEXT NOT NULL,
    criada_em  TEXT NOT NULL
);

CREATE TABLE llm_cache (
    chave      TEXT PRIMARY KEY,       -- sha256 do pedido (modelo, mensagens, parâmetros)
    papel      TEXT NOT NULL,
    modelo     TEXT NOT NULL,
    resposta   TEXT NOT NULL,          -- JSON de llm.Resposta
    criado_em  TEXT NOT NULL
);

-- Corpo íntegro (mensagens + resposta), gravado uma vez por conteúdo.
CREATE TABLE llm_corpo (
    sha       TEXT PRIMARY KEY,
    conteudo  TEXT NOT NULL
);

CREATE TABLE llm_chamada (
    id                INTEGER PRIMARY KEY,
    quando            TEXT NOT NULL,
    estado            TEXT NOT NULL CHECK (estado IN
                      ('ok', 'cache', 'erro', 'recusa', 'limite', 'modelo_indisponivel')),
    papel             TEXT NOT NULL,
    casa              TEXT NOT NULL,
    modelo_pedido     TEXT NOT NULL,
    modelo_usado      TEXT,
    tokens_in         INTEGER NOT NULL DEFAULT 0,
    tokens_out        INTEGER NOT NULL DEFAULT 0,
    custo_backend_usd REAL NOT NULL DEFAULT 0,
    duracao_ms        INTEGER NOT NULL DEFAULT 0,
    motivo_fim        TEXT,
    ticket            TEXT,
    tentativas        INTEGER NOT NULL DEFAULT 0,
    erro              TEXT,
    chave_cache       TEXT,
    corpo_sha         TEXT REFERENCES llm_corpo (sha),
    rodada_id         INTEGER,
    rotulo            TEXT
);

CREATE INDEX llm_chamada_por_rodada ON llm_chamada (rodada_id, id);
CREATE INDEX llm_chamada_por_quando ON llm_chamada (quando);

-- Ticket gravado ANTES do polling: o que estava em voo quando o worker caiu fica visível.
CREATE TABLE llm_ticket (
    id           TEXT PRIMARY KEY,
    papel        TEXT NOT NULL,
    casa         TEXT NOT NULL,
    modelo       TEXT NOT NULL,
    rodada_id    INTEGER,
    estado       TEXT NOT NULL CHECK (estado IN ('em_voo', 'pronto', 'falhou', 'perdido')),
    criado_em    TEXT NOT NULL,
    terminado_em TEXT
);
