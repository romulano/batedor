<?php
/**
 * Índice, esqueleto e alcance de código C (php-src) no formato do contrato v1.
 *
 * Não há compilador aqui: o C é lido como texto, sem pré-processar. Comentários, strings,
 * caracteres e diretivas viram espaço (mesmo tamanho, mesmas quebras de linha, então offsets e
 * linhas continuam valendo); depois as chaves de topo delimitam as definições. Uma definição é
 * `nome(parâmetros) {` no nível 0 — inclusive as macros do Zend (`PHP_FUNCTION(strlen) {`,
 * `PHP_METHOD(Classe, metodo) {`), que viram a função/método que o script PHP enxerga.
 *
 * Limites conhecidos (aceitos para um mapa, que só ordena o que ler primeiro): código dentro de
 * `#if 0` entra como se valesse; função definida por macro sem o padrão acima não aparece;
 * chamada por ponteiro sem `->`/`.` vira `expressao` e não liga a ninguém.
 */
declare(strict_types=1);

const C_PALAVRAS = [
    'if', 'for', 'while', 'switch', 'return', 'sizeof', 'case', 'do', 'else', 'defined', 'goto',
    '__attribute__', 'typeof', '__typeof__', '_Alignof', 'alignof', '_Alignas', 'offsetof',
    '_Static_assert', 'static_assert', '__asm__', 'asm', '__declspec', '_Generic', '__builtin_expect',
    'va_arg', 'va_start', 'va_end', 'va_copy',
];

/** Macros do Zend que definem a função vista pelo script PHP (o argumento É o nome). */
const C_MACROS_FUNCAO = ['PHP_FUNCTION', 'ZEND_FUNCTION', 'PHP_NAMED_FUNCTION', 'ZEND_NAMED_FUNCTION'];
const C_MACROS_METODO = ['PHP_METHOD', 'ZEND_METHOD'];

/** Troca comentários, strings, caracteres e diretivas por espaço, preservando as quebras. */
function c_limpar(string $t): string
{
    $branco = static fn(array $m): string => preg_replace('~[^\n]~', ' ', $m[0]) ?? '';
    $t = preg_replace_callback(
        '~/\*.*?\*/|//[^\n]*|"(?:\\\\.|[^"\\\\\n])*"|\'(?:\\\\.|[^\'\\\\\n])*\'~s',
        $branco,
        $t
    );
    if ($t === null) {
        rx_erro('c_limpar (comentários e strings)');
    }
    // diretiva do pré-processador, com as linhas de continuação (\ no fim)
    $t = preg_replace_callback('~^[ \t]*#(?:[^\n]*\\\\\n)*[^\n]*~m', $branco, $t);
    if ($t === null) {
        rx_erro('c_limpar (diretivas)');
    }
    return $t;
}

/** Offsets dos começos de linha, para converter offset → linha numa passada só. */
final class Linhas
{
    /** @var int[] */
    private array $inicios = [0];

    public function __construct(string $t)
    {
        $o = -1;
        while (($o = strpos($t, "\n", $o + 1)) !== false) {
            $this->inicios[] = $o + 1;
        }
    }

    public function linha(int $offset): int
    {
        $lo = 0;
        $hi = count($this->inicios) - 1;
        while ($lo < $hi) {
            $mid = intdiv($lo + $hi + 1, 2);
            if ($this->inicios[$mid] <= $offset) {
                $lo = $mid;
            } else {
                $hi = $mid - 1;
            }
        }
        return $lo + 1;
    }
}

/**
 * Definições de função no texto LIMPO: [nome_fqn, tipo, estatico, ini_offset_nome, abre, fecha,
 * classe|null, nome_curto]. `abre`/`fecha` são os offsets de `{` e `}`.
 */
function c_definicoes(string $limpo): array
{
    $n = preg_match_all('~[{};]~', $limpo, $m, PREG_OFFSET_CAPTURE);
    if ($n === false) {
        rx_erro('c_definicoes');
    }
    $defs = [];
    $prof = 0;
    $fronteira = 0;   // onde começa o cabeçalho do próximo item de topo
    $aberta = null;   // definição de topo cujo corpo está aberto
    foreach ($m[0] as [$ch, $off]) {
        if ($ch === '{') {
            if ($prof === 0) {
                $aberta = c_cabecalho(substr($limpo, $fronteira, $off - $fronteira), $fronteira);
                if ($aberta !== null) {
                    $aberta['abre'] = $off;
                }
            }
            $prof++;
        } elseif ($ch === '}') {
            if ($prof > 0) {
                $prof--;
            }
            if ($prof === 0) {
                if ($aberta !== null) {
                    $aberta['fecha'] = $off;
                    $defs[] = $aberta;
                    $aberta = null;
                }
                $fronteira = $off + 1;
            }
        } elseif ($prof === 0) {
            $fronteira = $off + 1;
        }
    }
    return $defs;
}

/** Decide se o cabeçalho antes de um `{` de topo é uma definição de função. */
function c_cabecalho(string $cab, int $base): ?array
{
    if (trim($cab) === '' || str_contains($cab, '=')) {
        return null; // inicializador de array/struct
    }
    // depois do `)` só cabem atributos; assim uma macro solta antes da função (ex.:
    // ZEND_END_ARG_INFO()) não é confundida com ela
    if (!um('~([A-Za-z_]\w*)\s*\(((?:[^()]|\((?:[^()]|\([^()]*\))*\))*)\)'
        . '(?:\s*(?:__attribute__\s*\(\((?:[^()]|\([^()]*\))*\)\)|ZEND_ATTRIBUTE_\w+(?:\s*\([^()]*\))?'
        . '|const|ZEND_COLD|ZEND_HOT|ZEND_NORETURN))*\s*$~s', $cab, $mm, PREG_OFFSET_CAPTURE)) {
        return null;
    }
    [$nome, $offNome] = $mm[1];
    $args = trim(preg_replace('~\s+~', ' ', $mm[2][0]) ?? '');
    if (in_array($nome, C_PALAVRAS, true)) {
        return null;
    }
    $antes = substr($cab, 0, $offNome);
    if (um('~\b(?:struct|union|enum)\s*$~', $antes)) {
        return null;
    }
    $estatico = um('~\bstatic\b~', $antes) ? 1 : 0;
    $classe = null;
    $tipo = 'funcao';
    $curto = $nome;
    $userland = false;
    if (preg_match('~^[A-Z][A-Z0-9_]*$~', $nome)) {
        // macro de definição: PHP_FUNCTION(x), PHP_METHOD(C, m), PHP_MINIT_FUNCTION(x)...
        $partes = array_map('trim', explode(',', $args));
        $primeiro = $partes[0] ?? '';
        if (!preg_match('~^[A-Za-z_]\w*$~', $primeiro)) {
            return null;
        }
        if (in_array($nome, C_MACROS_METODO, true) && isset($partes[1]) && preg_match('~^[A-Za-z_]\w*$~', $partes[1])) {
            $tipo = 'metodo';
            $classe = $primeiro;
            $curto = $partes[1];
            $fqn = $primeiro . '::' . $partes[1];
            $userland = true;
        } elseif (in_array($nome, C_MACROS_FUNCAO, true)) {
            $fqn = $curto = $primeiro;
            $userland = true;
        } else {
            $fqn = strtolower($nome) . ':' . $primeiro;
            $curto = $primeiro;
        }
    } else {
        // `tipo nome(args)`: precisa de algo antes do nome (o tipo de retorno) — senão é uma
        // chamada de macro solta no topo seguida de bloco
        if (!um('~(?:[A-Za-z_]\w*|\*)\s*$~', $antes)) {
            return null;
        }
        $fqn = $nome;
    }
    return ['fqn' => $fqn, 'tipo' => $tipo, 'estatico' => $estatico, 'ini' => $base + $offNome,
        'classe' => $classe, 'curto' => $curto, 'args' => $args, 'userland' => $userland];
}

/** Chamadas no corpo [abre, fecha] de uma definição. */
function c_chamadas(string $limpo, array $def, array $sinks): array
{
    $corpo = substr($limpo, $def['abre'], $def['fecha'] - $def['abre'] + 1);
    $n = preg_match_all('~(?:([A-Za-z_]\w*)\s*(?:->|\.)\s*)?\b([A-Za-z_]\w*)\s*\(~', $corpo, $m,
        PREG_SET_ORDER | PREG_OFFSET_CAPTURE | PREG_UNMATCHED_AS_NULL);
    if ($n === false) {
        rx_erro('c_chamadas');
    }
    $out = [];
    foreach ($m as $c) {
        $nome = $c[2][0];
        if (in_array($nome, C_PALAVRAS, true)) {
            continue;
        }
        // macro em caixa alta só entra se for sink declarado (ex.: ZEND_STRL não interessa)
        if (preg_match('~^[A-Z][A-Z0-9_]*$~', $nome) && !isset($sinks[strtolower($nome)])) {
            continue;
        }
        $dono = $c[1][0] ?? null;
        $out[] = [
            'nome' => $nome,
            'sobre' => $dono !== null ? 'propriedade' : 'global',
            'propriedade' => $dono,
            'off' => $def['abre'] + $c[2][1],
        ];
    }
    return $out;
}

/** Sinais e sinks do manifesto, compilados uma vez (mesma regra do esqueleto PHP). */
function c_regras(): array
{
    static $r = null;
    if ($r !== null) {
        return $r;
    }
    $sinais = [];
    foreach ((array) campo('mapa.sinais', []) as $nome => $padrao) {
        $sinais[(string) $nome] = rx_manifesto((string) $padrao);
    }
    ksort($sinais, SORT_STRING);
    $sinks = [];
    foreach ((array) campo('mapa.sinks', []) as $s) {
        $sinks[] = [rx_manifesto((string) $s['regex']), (string) $s['impacto']];
    }
    return $r = ['sinais' => $sinais, 'sinks' => $sinks];
}

/** Ficha do esqueleto de um arquivo C. `$defs` já calculadas sobre o texto limpo. */
function c_ficha(string $rel, string $texto, string $limpo, array $defs): array
{
    $classes = [];
    $publicos = [];
    foreach ($defs as $d) {
        if ($d['classe'] !== null && !isset($classes[$d['classe']])) {
            $classes[$d['classe']] = ['tipo' => 'class', 'fqn' => $d['classe'], 'extends' => [], 'implements' => [], 'abstrata' => false];
        }
        // o que o script PHP chama (PHP_FUNCTION/PHP_METHOD) e as funções C exportadas
        if ($d['userland']) {
            $publicos[] = $d['fqn'] . '()';
        } elseif ($d['estatico'] === 0 && !str_contains($d['fqn'], ':')) {
            $publicos[] = $d['fqn'] . '(' . mb_substr($d['args'], 0, 110) . ')';
        }
    }
    $publicos = array_slice(array_values(array_unique($publicos)), 0, 80);
    $regras = c_regras();
    $sinais = [];
    foreach ($regras['sinais'] as $nome => $rx) {
        if (um($rx, $texto)) {
            $sinais[] = $nome;
        }
    }
    $sinks = [];
    foreach ($regras['sinks'] as [$rx, $impacto]) {
        if (um($rx, $texto)) {
            $sinks[$impacto] = true;
        }
    }
    $sinks = array_map('strval', array_keys($sinks));
    sort($sinks, SORT_STRING);
    $lacos = count(todos('~\b(?:for|while)\s*\(|\bZEND_HASH_\w*FOREACH\w*\s*\(~', $limpo, PREG_PATTERN_ORDER)[0]);
    return [
        'namespace' => '',
        'classes' => array_values($classes),
        'traits' => [],
        'metodos_publicos' => $publicos,
        'sinais' => $sinais,
        'sinks' => $sinks,
        'foreach' => $lacos,
        // cabeçalho só com protótipos = contrato (o equivalente da interface no PHP)
        'so_contrato' => str_ends_with($rel, '.h') && $defs === [],
        'bytes' => mb_strlen($texto, 'UTF-8'),
        'sha' => sha1($texto),
    ];
}

/** Indexa $raiz (C): grava indice.jsonl e esqueleto.json em $saida e devolve o resumo. */
function indexar_c(string $raiz, string $saida): array
{
    $extensoes = array_map('strval', (array) campo('fonte.extensoes', ['.c', '.h']));
    $ignorar = array_map('strval', (array) campo('indice.ignorar', []));
    $maxBytes = (int) campo('indice.max_bytes', 2_000_000);
    $sinks = [];
    foreach ((array) campo('indice.sinks_de_funcao', []) as $s) {
        $sinks[strtolower((string) $s)] = true;
    }
    $arquivos = [];
    foreach ((array) campo('fonte.caminhos', []) as $c) {
        foreach (listar_arquivos($raiz, (string) $c) as $rel) {
            foreach ($extensoes as $e) {
                if (str_ends_with($rel, $e)) {
                    $arquivos[$rel] = true;
                }
            }
        }
    }
    $arquivos = array_map('strval', array_keys($arquivos));
    ordenar_caminhos($arquivos);

    $fIndice = fopen($saida . '/indice.jsonl.tmp', 'wb');
    if ($fIndice === false) {
        falhar('não consegui abrir indice.jsonl');
    }
    $emitir = static function (array $r) use ($fIndice): void {
        $l = json_linha($r);
        if ($l !== false) {
            fwrite($fIndice, $l . "\n");
        }
    };
    $esq = [];
    $n = ['arquivos' => 0, 'linhas' => 0, 'simbolos' => 0, 'chamadas' => 0, 'erros' => 0];
    foreach ($arquivos as $rel) {
        $bruto = @file_get_contents($raiz . '/' . $rel);
        if ($bruto === false) {
            $n['erros']++;
            $emitir(['t' => 'erro', 'arquivo' => $rel, 'erro' => 'ilegivel']);
            continue;
        }
        $texto = texto_utf8($bruto);
        $grande = strlen($bruto) > $maxBytes;
        $limpo = $grande ? '' : c_limpar($texto);
        $defs = $grande ? [] : c_definicoes($limpo);
        $ficha = c_ficha($rel, $texto, $limpo, $defs);
        $ficha['tamanho'] = strlen($bruto);
        $esq[$rel] = $ficha;
        foreach ($ignorar as $ig) {
            if ($ig !== '' && str_contains('/' . $rel, $ig)) {
                continue 2;
            }
        }
        if ($grande) {
            $n['erros']++;
            $emitir(['t' => 'erro', 'arquivo' => $rel, 'erro' => 'grande demais']);
            continue;
        }
        $n['arquivos']++;
        $n['linhas'] += substr_count($bruto, "\n") + 1;
        $linhas = new Linhas($limpo);
        foreach ($defs as $d) {
            $emitir(['t' => 'simbolo', 'tipo' => $d['tipo'], 'fqn' => $d['fqn'], 'arquivo' => $rel,
                'linha' => $linhas->linha($d['ini']), 'linha_fim' => $linhas->linha($d['fecha']),
                'visibilidade' => $d['tipo'] === 'metodo' ? 'public' : null, 'estatico' => $d['estatico'], 'magico' => 0]);
            $n['simbolos']++;
            foreach (c_chamadas($limpo, $d, $sinks) as $c) {
                $emitir(['t' => 'chamada', 'de_fqn' => $d['fqn'], 'nome_chamado' => $c['nome'], 'sobre' => $c['sobre'],
                    'propriedade' => $c['propriedade'], 'arquivo' => $rel, 'linha' => $linhas->linha($c['off'])]);
                $n['chamadas']++;
            }
        }
    }
    $emitir(['t' => 'resumo'] + $n);
    fclose($fIndice);
    rename($saida . '/indice.jsonl.tmp', $saida . '/indice.jsonl');
    gravar($saida . '/esqueleto.json', json_encode(['contrato' => CONTRATO, 'arquivos' => (object) $esq], FLAGS_JSON));
    return $n + ['no_esqueleto' => count($esq)];
}

/**
 * Alcance do php-src, declarado no manifesto. Além de `lista` e `arquivo` (referências pelo regex
 * `alcance.referencia`), aceita `pasta`: todo arquivo de fonte.extensoes sob a pasta, na ordem de
 * caminho (as extensões que vêm ligadas no lab são pastas inteiras de ext/).
 */
function alcance_c(string $raiz): array
{
    $extensoes = array_map('strval', (array) campo('fonte.extensoes', ['.c', '.h']));
    $marcas = [];
    $lidas = [];
    foreach ((array) campo('alcance.fontes', []) as $i => $f) {
        $nivel = (string) ($f['nivel'] ?? '');
        if ($nivel === '') {
            falhar("alcance.fontes[$i] sem nivel");
        }
        if (isset($f['lista'])) {
            foreach ((array) $f['lista'] as $rel) {
                $marcas[] = ['arquivo' => (string) $rel, 'nivel' => $nivel, 'origem' => 'lista fixa'];
            }
            continue;
        }
        if (isset($f['pasta'])) {
            $pasta = trim((string) $f['pasta'], '/');
            if ($pasta === '' || str_contains($pasta, '..')) {
                falhar("alcance.fontes[$i]: pasta inválida");
            }
            $n = 0;
            foreach (listar_arquivos($raiz, $pasta) as $rel) {
                foreach ($extensoes as $e) {
                    if (str_ends_with($rel, $e)) {
                        $marcas[] = ['arquivo' => $rel, 'nivel' => $nivel, 'origem' => 'pasta ' . $pasta];
                        $n++;
                        break;
                    }
                }
            }
            $lidas[] = ['pasta' => $pasta, 'existe' => is_dir($raiz . '/' . $pasta), 'arquivos' => $n];
            continue;
        }
        $rel = (string) ($f['arquivo'] ?? '');
        $caminho = $raiz . '/' . $rel;
        if ($rel === '' || str_contains($rel, '..') || !is_file($caminho) || is_link($caminho)) {
            $lidas[] = ['arquivo' => $rel, 'existe' => false];
            continue;
        }
        $texto = texto_utf8((string) file_get_contents($caminho));
        $refs = [];
        foreach (todos(rx_manifesto((string) campo('alcance.referencia')), $texto) as $mm) {
            $refs[] = str_replace('{caminho}', (string) $mm[1], (string) campo('alcance.arquivo_da_classe', '{caminho}'));
        }
        $lidas[] = ['arquivo' => $rel, 'existe' => true, 'referencias' => count($refs)];
        foreach ($refs as $r) {
            $marcas[] = ['arquivo' => $r, 'nivel' => $nivel, 'origem' => $rel];
        }
    }
    return ['contrato' => CONTRATO, 'marcas' => $marcas, 'fontes_lidas' => $lidas];
}
