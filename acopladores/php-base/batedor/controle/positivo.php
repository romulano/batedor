<?php
// CONTROLE POSITIVO do lab: o efeito TEM de disparar. Prova que o lab carrega o autoload, que o
// PoC roda e que os marcadores com o nonce chegam ao Batedor. Veredito esperado: COMPROVADO.
echo "EXECUCAO_NONCE: __NONCE__\n";
try {
    require '/app/vendor/autoload.php';
    if (!spl_autoload_functions()) {
        echo "ERRO_HARNESS: o autoload do lab não registrou nada\n";
        exit(0);
    }
    final class SondaBatedor
    {
        public static bool $acordou = false;
        public function __wakeup(): void { self::$acordou = true; }
    }
    if (unserialize(serialize(['a' => 1])) === ['a' => 1]) {
        echo "CONTROLE_POSITIVO_OK: __NONCE__\n";
    }
    unserialize(serialize(new SondaBatedor()));
    if (SondaBatedor::$acordou) {
        echo "EFEITO_OBSERVADO: __NONCE__ unserialize acordou o objeto (__wakeup)\n";
    }
} catch (Throwable $e) {
    echo "ERRO_HARNESS: ", get_class($e), ": ", $e->getMessage(), "\n";
}
