<?php
/**
 * Utilidades comuns do contrato de acoplador v1 (lado PHP).
 *
 * Contrato (resumo — completo em acopladores/CONTRATO.md):
 *   /alvo   código do alvo, SOMENTE LEITURA
 *   /saida  onde o comando grava o que produz
 *   saída padrão: um JSON (resumo do comando)
 *   código de saída: 0 ok · 2 uso errado · 3 não implementado · outro = falha
 */
declare(strict_types=1);

const CONTRATO = 1;
const FLAGS_JSON = JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE | JSON_INVALID_UTF8_SUBSTITUTE;
const SAIDA_NAO_IMPLEMENTADO = 3;

ini_set('memory_limit', '1536M');
// Os regex do esqueleto atravessam arquivos inteiros (RE_METODO com `.*?` e /s). O limite padrão
// de backtracking do PCRE faria preg_* devolver false em arquivo grande — e falso silencioso viraria
// "arquivo sem método". Limite alto + checagem de erro em toda chamada.
ini_set('pcre.backtrack_limit', '200000000');
ini_set('pcre.recursion_limit', '2000000');
ini_set('pcre.jit', '0');
mb_substitute_character(0xFFFD);

function raiz_acoplador(): string
{
    return getenv('BATEDOR_ACOPLADOR_RAIZ') ?: '/batedor';
}

function manifesto(): array
{
    static $m = null;
    if ($m === null) {
        $bruto = file_get_contents(raiz_acoplador() . '/manifesto.json');
        if ($bruto === false) {
            falhar('manifesto.json ausente na imagem');
        }
        $m = json_decode($bruto, true, 512, JSON_THROW_ON_ERROR);
    }
    return $m;
}

/** Lê um campo aninhado do manifesto: campo('fonte.caminhos', []). */
function campo(string $caminho, mixed $padrao = null): mixed
{
    $v = manifesto();
    foreach (explode('.', $caminho) as $p) {
        if (!is_array($v) || !array_key_exists($p, $v)) {
            return $padrao;
        }
        $v = $v[$p];
    }
    return $v;
}

function json_linha(array $registro): string|false
{
    return json_encode($registro, FLAGS_JSON);
}

function responder(array $resumo, int $codigo = 0): never
{
    echo json_encode($resumo, FLAGS_JSON | JSON_PRETTY_PRINT), "\n";
    exit($codigo);
}

function falhar(string $msg, int $codigo = 1): never
{
    fwrite(STDERR, "erro: $msg\n");
    echo json_encode(['erro' => $msg], FLAGS_JSON), "\n";
    exit($codigo);
}

function nao_implementado(string $comando): never
{
    echo json_encode(['erro' => 'nao_implementado', 'comando' => $comando,
        'acoplador' => campo('nome')], FLAGS_JSON), "\n";
    exit(SAIDA_NAO_IMPLEMENTADO);
}

/** Grava atômico (tmp + rename) para o Batedor nunca ler arquivo pela metade. */
function gravar(string $arquivo, string $conteudo): void
{
    $tmp = $arquivo . '.tmp';
    if (file_put_contents($tmp, $conteudo) === false || !rename($tmp, $arquivo)) {
        falhar("não consegui gravar $arquivo");
    }
}

function dir_saida(): string
{
    $d = getenv('BATEDOR_SAIDA') ?: '/saida';
    if (!is_dir($d) || !is_writable($d)) {
        falhar("$d não existe ou não é gravável");
    }
    return rtrim($d, '/');
}

function dir_alvo(): string
{
    $d = getenv('BATEDOR_ALVO') ?: '/alvo';
    if (!is_dir($d)) {
        falhar("$d não existe");
    }
    return rtrim($d, '/');
}

/**
 * Texto como o Python o lê com `errors="replace"`: byte inválido vira U+FFFD. Todos os regex do
 * esqueleto rodam sobre ESTE texto, com /u (que no PHP liga também o UCP: \w, \b e \s Unicode,
 * como no `re` do Python).
 */
function texto_utf8(string $bruto): string
{
    return mb_check_encoding($bruto, 'UTF-8') ? $bruto : mb_scrub($bruto, 'UTF-8');
}

function rx_erro(string $onde): never
{
    falhar("regex falhou em $onde: " . preg_last_error_msg());
}

/** preg_match_all com checagem de erro (false silencioso vira falha visível). */
function todos(string $rx, string $texto, int $flags = PREG_SET_ORDER): array
{
    $r = preg_match_all($rx, $texto, $m, $flags | PREG_UNMATCHED_AS_NULL);
    if ($r === false) {
        rx_erro($rx);
    }
    return $m;
}

function um(string $rx, string $texto, ?array &$m = null, int $flags = 0, int $desloc = 0): bool
{
    $r = preg_match($rx, $texto, $m, $flags | PREG_UNMATCHED_AS_NULL, $desloc);
    if ($r === false) {
        rx_erro($rx);
    }
    return $r === 1;
}

/**
 * Converte um regex no dialeto do Python (`re`) para PCRE com /u. Os regex do manifesto são
 * escritos como no antigo; aqui só se acrescenta o delimitador e as flags.
 */
function rx_manifesto(string $padrao, string $flags = ''): string
{
    return '~' . str_replace('~', '\~', $padrao) . '~u' . $flags;
}

/**
 * Ordem de arquivos igual ao `sorted()` de Path do Python: compara as PARTES do caminho, não a
 * string inteira ("a/b.php" vem antes de "a-b/c.php").
 */
function ordenar_caminhos(array &$caminhos): void
{
    usort($caminhos, static function (string $a, string $b): int {
        $pa = explode('/', $a);
        $pb = explode('/', $b);
        $n = min(count($pa), count($pb));
        for ($i = 0; $i < $n; $i++) {
            $c = strcmp($pa[$i], $pb[$i]);
            if ($c !== 0) {
                return $c;
            }
        }
        return count($pa) <=> count($pb);
    });
}

/**
 * Arquivos sob $raiz/$sub, recursivo, relativos a $raiz. Não segue link simbólico (o alvo é
 * código de terceiro: link para fora da árvore não entra).
 */
function listar_arquivos(string $raiz, string $sub): array
{
    $base = $raiz . '/' . trim($sub, '/');
    if (!is_dir($base)) {
        return [];
    }
    $saida = [];
    $it = new RecursiveIteratorIterator(
        new RecursiveDirectoryIterator($base, FilesystemIterator::SKIP_DOTS),
        RecursiveIteratorIterator::LEAVES_ONLY
    );
    foreach ($it as $f) {
        if ($f->isLink() || !$f->isFile()) {
            continue;
        }
        $saida[] = ltrim(substr($f->getPathname(), strlen($raiz)), '/');
    }
    ordenar_caminhos($saida);
    return $saida;
}
