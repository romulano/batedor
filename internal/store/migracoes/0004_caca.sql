-- F5 — ciclo de caça: a rodada (o relógio) e os itens (uma hipótese e o que aconteceu com ela).
-- O estado vivo completo fica em $DADOS/rodadas/<pasta>/estado.json e laudo.md; aqui fica o que o
-- site lista, filtra e conta sem abrir arquivo.

CREATE TABLE rodada (
    id              INTEGER PRIMARY KEY,
    job_id          INTEGER REFERENCES job (id),
    acoplador_id    INTEGER NOT NULL REFERENCES acoplador (id),
    acoplador       TEXT NOT NULL,
    pasta           TEXT NOT NULL,             -- relativa à pasta de dados
    parametros_json TEXT NOT NULL,
    duble           INTEGER NOT NULL DEFAULT 0, -- 1 = ensaio sem modelo (o dublê respondeu)
    situacao        TEXT NOT NULL CHECK (situacao IN ('rodando', 'encerrando', 'encerrada', 'interrompida', 'erro')),
    estado          TEXT NOT NULL DEFAULT '',  -- texto do motivo/estado, como o laudo mostra
    fase            TEXT NOT NULL DEFAULT '',
    tag_atual       TEXT NOT NULL DEFAULT '',
    ciclos          INTEGER NOT NULL DEFAULT 0,
    hipoteses       INTEGER NOT NULL DEFAULT 0,
    submetidas      INTEGER NOT NULL DEFAULT 0,
    comprovados     INTEGER NOT NULL DEFAULT 0,
    indisponiveis   INTEGER NOT NULL DEFAULT 0,
    chamadas        INTEGER NOT NULL DEFAULT 0,
    horas           REAL NOT NULL,
    corrido_h       REAL NOT NULL DEFAULT 0,
    restante_h      REAL NOT NULL DEFAULT 0,
    parar_pedido    INTEGER NOT NULL DEFAULT 0,
    criado_em       TEXT NOT NULL,
    atualizado_em   TEXT NOT NULL,
    terminado_em    TEXT
);

CREATE INDEX rodada_por_situacao ON rodada (situacao, id);

CREATE TABLE item (
    id          INTEGER PRIMARY KEY,
    rodada_id   INTEGER NOT NULL REFERENCES rodada (id) ON DELETE CASCADE,
    n           INTEGER NOT NULL,              -- ordem na rodada (1, 2, …)
    parte       TEXT NOT NULL,
    tag         TEXT NOT NULL DEFAULT '',
    estado      TEXT NOT NULL,
    veredito    TEXT NOT NULL DEFAULT '',
    classe      TEXT NOT NULL DEFAULT '',
    onde        TEXT NOT NULL DEFAULT '',
    dados_json  TEXT NOT NULL,
    criado_em   TEXT NOT NULL,
    UNIQUE (rodada_id, n)
);

CREATE INDEX item_por_veredito ON item (rodada_id, veredito);
