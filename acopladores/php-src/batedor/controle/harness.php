<?php
// ERRO DE HARNESS: o experimento quebra antes de exercitar o ponto (a função do gatilho não
// existe nesta compilação). O Batedor tem de classificar como INVALIDO, nunca como "sem falha".
echo "EXECUCAO_NONCE: __NONCE__\n";
$r = batedor_filho('<?php batedor_funcao_que_nao_existe(1);');
if (str_contains($r['saida'] . $r['erro'], 'Call to undefined function')) {
    echo "ERRO_HARNESS: o gatilho chama uma função que não existe nesta compilação\n";
} else {
    echo "CONTROLE_POSITIVO_OK: __NONCE__\n";
}
