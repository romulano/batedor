-- F3 — acopladores (imagem local + manifesto + autoteste + aprovação), corpus e mapas.

CREATE TABLE acoplador (
    id              INTEGER PRIMARY KEY,
    nome            TEXT NOT NULL,
    versao          TEXT NOT NULL,
    tipo            TEXT NOT NULL,            -- valor aberto, conferido contra a configuração
    imagem          TEXT NOT NULL,            -- como o dono informou
    digest          TEXT NOT NULL UNIQUE,     -- id sha256 da imagem: é por ele que o Batedor roda
    manifesto_json  TEXT NOT NULL,            -- o original, como a imagem devolveu
    estado          TEXT NOT NULL CHECK (estado IN
                    ('inspecionado', 'autoteste_passou', 'autoteste_reprovou', 'aprovado', 'desativado')),
    autoteste_json  TEXT,
    adicionado_em   TEXT NOT NULL,
    testado_em      TEXT,
    aprovado_em     TEXT,
    desativado_em   TEXT
);

CREATE INDEX acoplador_por_nome ON acoplador (nome, estado);

CREATE TABLE corpus (
    id            INTEGER PRIMARY KEY,
    acoplador_id  INTEGER NOT NULL REFERENCES acoplador (id),
    espelho       TEXT NOT NULL,
    total         INTEGER NOT NULL,
    com_correcao  INTEGER NOT NULL,
    arquivo       TEXT NOT NULL,              -- relativo à pasta de dados
    criado_em     TEXT NOT NULL
);

CREATE TABLE mapa (
    id            INTEGER PRIMARY KEY,
    acoplador_id  INTEGER NOT NULL REFERENCES acoplador (id),
    tag           TEXT NOT NULL,              -- "*" no retro de todas as tags
    tipo          TEXT NOT NULL CHECK (tipo IN ('mapa', 'retro_todas')),
    resumo_json   TEXT NOT NULL,
    pasta         TEXT NOT NULL,              -- relativa à pasta de dados
    job_id        INTEGER REFERENCES job (id),
    criado_em     TEXT NOT NULL
);

CREATE INDEX mapa_por_tag ON mapa (acoplador_id, tag, id);
