<?php
/**
 * Esqueleto estático de um arquivo PHP (porte exato de `persistente_mapa.ficha_estatica`).
 *
 * Os regex da LINGUAGEM (namespace, use, classe, método, trait) ficam aqui; os do FRAMEWORK
 * (sinais e sinks) vêm do manifesto. Tudo roda sobre o texto decodificado como o Python fazia.
 */
declare(strict_types=1);

const RE_NS = '~^\s*namespace\s+([\w\\\\]+)\s*;~mu';
const RE_USE = '~^use\s+([\w\\\\]+)(?:\s+as\s+(\w+))?\s*;~mu';
const RE_CLASSE = '~^[ \t]*(?:(?:abstract|final|readonly)\s+)*(class|interface|trait|enum)\s+(\w+)'
    . '(?:\s*:\s*\w+)?(?:\s+extends\s+([\w\\\\]+(?:\s*,\s*[\w\\\\]+)*))?'
    . '(?:\s+implements\s+([\w\\\\,\s]+?))?\s*\{~mu';
const RE_METODO = '~^[ \t]*((?:(?:public|protected|private|static|final|abstract)\s+)*)function\s+&?(\w+)'
    . '\s*\((.*?)\)\s*(?::\s*([?\w\\\\|&()]+))?\s*[{;]~msu';
const RE_TRAIT = '~^[ \t]{4,}use\s+([\w\\\\]+(?:\s*,\s*[\w\\\\]+)*)\s*[;{]~mu';
const RE_FOREACH = '~\bforeach\s*\(~u';

/** strip() do Python para o que interessa aqui (espaço, tab, quebras). */
function py_strip(string $s): string
{
    return preg_replace('~^\s+|\s+$~u', '', $s) ?? $s;
}

function resolver_nome(string $nome, string $ns, array $usos): string
{
    $nome = py_strip($nome);
    if (str_starts_with($nome, '\\')) {
        return substr($nome, 1);
    }
    $partes = explode('\\', $nome, 2);
    $cabeca = $partes[0];
    $resto = $partes[1] ?? '';
    if (array_key_exists($cabeca, $usos)) {
        return $usos[$cabeca] . ($resto !== '' ? '\\' . $resto : '');
    }
    return $ns !== '' ? $ns . '\\' . $nome : $nome;
}

/** Itens de uma lista "A, B , C" já resolvidos (vazios descartados). */
function lista_resolvida(?string $bruto, string $ns, array $usos): array
{
    $saida = [];
    foreach (explode(',', $bruto ?? '') as $x) {
        if (py_strip($x) === '') {
            continue;
        }
        $saida[] = resolver_nome($x, $ns, $usos);
    }
    return $saida;
}

/** Sinais e sinks do manifesto, compilados uma vez. */
function regras_do_framework(): array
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

function ficha_estatica(string $texto): array
{
    $ns = um(RE_NS, $texto, $m) ? (string) $m[1] : '';
    $usos = [];
    foreach (todos(RE_USE, $texto) as $u) {
        $fqn = (string) $u[1];
        $alias = $u[2] ?? null;
        $chave = ($alias !== null && $alias !== '') ? $alias : substr($fqn, (int) strrpos('\\' . $fqn, '\\'));
        $usos[$chave] = $fqn;
    }
    $classes = [];
    foreach (todos(RE_CLASSE, $texto) as $c) {
        [$tipo, $nome] = [(string) $c[1], (string) $c[2]];
        $classes[] = [
            'tipo' => $tipo,
            'fqn' => $ns !== '' ? $ns . '\\' . $nome : $nome,
            'extends' => lista_resolvida($c[3] ?? null, $ns, $usos),
            'implements' => lista_resolvida($c[4] ?? null, $ns, $usos),
            'abstrata' => um('~\babstract\s+(?:final\s+|readonly\s+)*class\s+' . $nome . '~u', $texto),
        ];
    }
    $traits = [];
    foreach (todos(RE_TRAIT, $texto) as $t) {
        foreach (explode(',', (string) $t[1]) as $x) {
            if (py_strip($x) !== '') {
                $traits[resolver_nome($x, $ns, $usos)] = true;
            }
        }
    }
    $traits = array_map('strval', array_keys($traits));
    sort($traits, SORT_STRING);

    $metodos = [];
    foreach (todos(RE_METODO, $texto) as $mm) {
        $mods = (string) $mm[1];
        if (str_contains($mods, 'private') || str_contains($mods, 'protected')) {
            continue;
        }
        $args = py_strip(preg_replace('~\s+~u', ' ', (string) ($mm[3] ?? '')) ?? '');
        $ret = $mm[4] ?? null;
        $metodos[] = (str_contains($mods, 'static') ? 'static ' : '') . $mm[2] . '(' . mb_substr($args, 0, 110) . ')'
            . (($ret !== null && $ret !== '') ? ': ' . $ret : '');
    }

    $regras = regras_do_framework();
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

    $soContrato = $classes !== [];
    foreach ($classes as $c) {
        if ($c['tipo'] !== 'interface') {
            $soContrato = false;
        }
    }
    return [
        'namespace' => $ns,
        'classes' => $classes,
        'traits' => $traits,
        'metodos_publicos' => $metodos,
        'sinais' => $sinais,
        'sinks' => $sinks,
        'foreach' => count(todos(RE_FOREACH, $texto, PREG_PATTERN_ORDER)[0]),
        'so_contrato' => $soContrato,
        'bytes' => mb_strlen($texto, 'UTF-8'),
        'sha' => sha1($texto),
    ];
}
