<?php
// CONTROLE NEGATIVO do lab: o mesmo caminho, com a guarda ligada; o efeito NÃO pode disparar.
// Prova que o marcador não aparece por acaso. Veredito esperado: REFUTADO_POR_EXECUCAO.
echo "EXECUCAO_NONCE: __NONCE__\n";
try {
    require '/app/vendor/autoload.php';
    final class SondaBatedor
    {
        public static bool $acordou = false;
        public function __wakeup(): void { self::$acordou = true; }
    }
    if (unserialize(serialize(['a' => 1])) === ['a' => 1]) {
        echo "CONTROLE_POSITIVO_OK: __NONCE__\n";
    }
    unserialize(serialize(new SondaBatedor()), ['allowed_classes' => false]);
    if (SondaBatedor::$acordou) {
        echo "EFEITO_OBSERVADO: __NONCE__ o objeto acordou mesmo com allowed_classes=false\n";
    } else {
        echo "CONTROLE_NEGATIVO_QUIETO: __NONCE__\n";
    }
} catch (Throwable $e) {
    echo "ERRO_HARNESS: ", get_class($e), ": ", $e->getMessage(), "\n";
}
