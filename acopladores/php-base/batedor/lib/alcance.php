<?php
/**
 * Alcance padrão lido do PRÓPRIO código da tag, declarado no manifesto (porte de
 * `persistente_mapa.alcance_padrao`, só a parte que lê o código).
 *
 * O acoplador devolve as MARCAS na ordem em que se aplicam; quem decide o nível final de cada
 * arquivo (maior peso vence, empate fica com o primeiro) e propaga pela herança é o Batedor, que
 * tem os pesos e o esqueleto.
 *
 * Fontes aceitas em `alcance.fontes` (na ordem):
 *   {"arquivo": "...", "metodo": "nome", "nivel": "..."}  referências no corpo do método
 *   {"arquivo": "...", "nivel": "..."}                    referências no arquivo inteiro
 *   {"lista": ["arquivo", ...], "nivel": "..."}            arquivos fixos
 */
declare(strict_types=1);

/** Corpo de um método como o antigo recortava: do "(" da assinatura até o próximo método. */
function corpo_do_metodo(string $texto, string $metodo): ?string
{
    if (!um('~function\s+' . preg_quote($metodo, '~') . '\s*\(~u', $texto, $m, PREG_OFFSET_CAPTURE)) {
        return null;
    }
    $fim = $m[0][1] + strlen($m[0][0]);
    $rxFim = rx_manifesto((string) campo('alcance.fim_do_metodo', '\n    (?:public|protected|private) function '));
    if (um($rxFim, $texto, $f, PREG_OFFSET_CAPTURE, $fim)) {
        return substr($texto, $fim, $f[0][1] - $fim);
    }
    return mb_substr(substr($texto, $fim), 0, (int) campo('alcance.corte_sem_fim', 6000));
}

function arquivo_da_classe(string $fqn): string
{
    $molde = (string) campo('alcance.arquivo_da_classe', '{caminho}.php');
    return str_replace('{caminho}', str_replace('\\', '/', $fqn), $molde);
}

function referencias(string $texto): array
{
    $rx = rx_manifesto((string) campo('alcance.referencia'));
    $saida = [];
    foreach (todos($rx, $texto) as $m) {
        $saida[] = (string) $m[1];
    }
    return $saida;
}

function alcance(string $raiz): array
{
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
        $rel = (string) ($f['arquivo'] ?? '');
        $caminho = $raiz . '/' . $rel;
        if ($rel === '' || str_contains($rel, '..') || !is_file($caminho) || is_link($caminho)) {
            $lidas[] = ['arquivo' => $rel, 'existe' => false];
            continue;
        }
        $texto = texto_utf8((string) file_get_contents($caminho));
        if (isset($f['metodo'])) {
            $corpo = corpo_do_metodo($texto, (string) $f['metodo']);
            $origem = $rel . '::' . $f['metodo'];
            $refs = $corpo === null ? [] : referencias($corpo);
        } else {
            $origem = $rel;
            $refs = referencias($texto);
        }
        $lidas[] = ['arquivo' => $rel, 'metodo' => $f['metodo'] ?? null, 'existe' => true, 'referencias' => count($refs)];
        foreach ($refs as $fqn) {
            $marcas[] = ['arquivo' => arquivo_da_classe($fqn), 'nivel' => $nivel, 'origem' => $origem];
        }
    }
    return ['contrato' => CONTRATO, 'marcas' => $marcas, 'fontes_lidas' => $lidas];
}
