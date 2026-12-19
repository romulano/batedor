<?php
/**
 * executar ARQ: roda o PoC /poc/ARQ no lab (/app só leitura, /lab opcional), sem rede (quem monta
 * a rede é o Batedor). A saída do PoC passa direto e o código de saída É o do PoC — 124 quando
 * estoura BATEDOR_TEMPO. Quem julga é o Batedor, pelos marcadores com o nonce.
 *
 * executar --conferir: imprime em JSON o PHP, as extensões carregadas e a versão do framework
 * (manifesto lab.conferir), para o Batedor conferir que o lab é o da rodada.
 */
declare(strict_types=1);
require_once raiz_acoplador() . '/lib/lab.php';

$ext = extensoes_pedidas();
if (($args[0] ?? '') === '--conferir') {
    responder(conferir_versao($ext));
}
$arq = arquivo_poc($args[0] ?? null);
$tempo = max(1, min(3600, (int) (getenv('BATEDOR_TEMPO') ?: 120)));
$cmd = array_merge(['timeout', '-k', '5', (string) $tempo, 'php'], args_php($ext), [$arq]);
// passthru sem shell: proc_open com os descritores do próprio container (a saída não é copiada,
// então PoC que imprime muito não estoura a memória deste processo).
$p = proc_open($cmd, [0 => ['file', '/dev/null', 'r'], 1 => STDOUT, 2 => STDERR], $pipes, DIR_APP);
if (!is_resource($p)) {
    falhar('não consegui iniciar o PHP do PoC');
}
exit(proc_close($p));
