<?php
// ERRO DE HARNESS: o experimento quebra antes de exercitar o ponto. O Batedor tem de classificar
// como INVALIDO (nunca como "não tem falha").
echo "EXECUCAO_NONCE: __NONCE__\n";
try {
    require '/app/vendor/autoload.php';
    $x = new \Batedor\ClasseQueNaoExiste();
    echo "CONTROLE_POSITIVO_OK: __NONCE__\n";
} catch (Throwable $e) {
    echo "ERRO_HARNESS: ", get_class($e), ": ", $e->getMessage(), "\n";
}
