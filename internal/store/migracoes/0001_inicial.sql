-- F0 — fundação: estado dos processos, fila de jobs entre web e worker, e eventos (log ao vivo).
-- As tabelas da caça (alvo, rodada, item, portão...) entram nas fases que as usam.

CREATE TABLE componente (
    nome          TEXT PRIMARY KEY,
    papel         TEXT NOT NULL,
    versao        TEXT NOT NULL,
    estado_json   TEXT NOT NULL,
    atualizado_em TEXT NOT NULL
);

CREATE TABLE job (
    id              INTEGER PRIMARY KEY,
    tipo            TEXT NOT NULL,
    parametros_json TEXT NOT NULL DEFAULT '{}',
    estado          TEXT NOT NULL CHECK (estado IN
                    ('pendente', 'rodando', 'concluido', 'erro', 'cancelado', 'interrompido')),
    resultado_json  TEXT,
    erro            TEXT,
    worker          TEXT,
    criado_em       TEXT NOT NULL,
    iniciado_em     TEXT,
    terminado_em    TEXT
);

CREATE INDEX job_por_estado ON job (estado, id);

CREATE TABLE evento (
    id         INTEGER PRIMARY KEY,
    job_id     INTEGER REFERENCES job (id) ON DELETE CASCADE,
    nivel      TEXT NOT NULL,
    mensagem   TEXT NOT NULL,
    dados_json TEXT,
    criado_em  TEXT NOT NULL
);

CREATE INDEX evento_por_job ON evento (job_id, id);
