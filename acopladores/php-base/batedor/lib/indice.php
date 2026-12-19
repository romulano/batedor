<?php
/**
 * Índice de símbolos e chamadas via nikic/PHP-Parser (porte de `php/indexar.php` do antigo).
 * Formato padrão do contrato: um JSON por linha, discriminado por "t" (simbolo | chamada | erro |
 * resumo); o resumo é sempre a última linha.
 */
declare(strict_types=1);

require_once raiz_acoplador() . '/parser/vendor/autoload.php';

use PhpParser\Node;
use PhpParser\NodeTraverser;
use PhpParser\NodeVisitor\NameResolver;
use PhpParser\NodeVisitorAbstract;
use PhpParser\ParserFactory;

const MAGICOS = [
    '__destruct', '__wakeup', '__unserialize', '__tostring', '__get', '__set', '__call',
    '__callstatic', '__invoke', '__isset', '__unset', '__sleep', '__serialize', '__set_state',
    '__construct', '__clone',
];

final class VisitanteIndice extends NodeVisitorAbstract
{
    public array $simbolos = [];
    public array $chamadas = [];
    private ?string $classeAtual = null;
    private string $escopoAtual = '{arquivo}';

    /** @param array<string,bool> $sinks nomes curtos (minúsculos) de função global que entram */
    public function __construct(private string $arquivo, private array $sinks)
    {
    }

    public function enterNode(Node $no)
    {
        if ($no instanceof Node\Stmt\ClassLike) {
            $nome = isset($no->namespacedName) ? $no->namespacedName->toString() : ($no->name->name ?? '{anonima}');
            $this->classeAtual = $nome;
            $tipo = match (true) {
                $no instanceof Node\Stmt\Interface_ => 'interface',
                $no instanceof Node\Stmt\Trait_ => 'trait',
                $no instanceof Node\Stmt\Enum_ => 'enum',
                default => 'classe',
            };
            $this->simbolo($tipo, $nome, $no->getStartLine(), $no->getEndLine(), null, 0, 0);
        } elseif ($no instanceof Node\Stmt\ClassMethod) {
            $m = $no->name->name;
            $fqn = ($this->classeAtual ?? '{sem_classe}') . '::' . $m;
            $this->escopoAtual = $fqn;
            $vis = $no->isPrivate() ? 'private' : ($no->isProtected() ? 'protected' : 'public');
            $this->simbolo('metodo', $fqn, $no->getStartLine(), $no->getEndLine(), $vis,
                $no->isStatic() ? 1 : 0, in_array(strtolower($m), MAGICOS, true) ? 1 : 0);
        } elseif ($no instanceof Node\Stmt\Function_) {
            $fqn = isset($no->namespacedName) ? $no->namespacedName->toString() : $no->name->name;
            $this->escopoAtual = $fqn;
            $this->simbolo('funcao', $fqn, $no->getStartLine(), $no->getEndLine(), null, 0, 0);
        } elseif ($no instanceof Node\Expr\MethodCall) {
            [$sobre, $prop] = $this->sobreOQue($no->var);
            $this->aresta($no->name instanceof Node\Identifier ? $no->name->name : '{dinamico}', $sobre, $prop, $no->getStartLine());
        } elseif ($no instanceof Node\Expr\StaticCall) {
            $cls = $no->class instanceof Node\Name ? $no->class->toString() : '{dinamico}';
            $m = $no->name instanceof Node\Identifier ? $no->name->name : '{dinamico}';
            $this->aresta($cls . '::' . $m, 'estatico', null, $no->getStartLine());
        } elseif ($no instanceof Node\Expr\FuncCall) {
            $nome = $no->name instanceof Node\Name ? $no->name->toString() : '{dinamico}';
            $curto = strtolower(substr($nome, (int) strrpos('\\' . $nome, '\\')));
            if ($nome !== '{dinamico}' && !isset($this->sinks[$curto])) {
                return null; // só função global que é sink — senão o grafo explode
            }
            $this->aresta($nome, 'global', null, $no->getStartLine());
        }
        return null;
    }

    private function simbolo(string $tipo, string $fqn, int $ini, int $fim, ?string $vis, int $est, int $mag): void
    {
        $this->simbolos[] = [
            'tipo' => $tipo, 'fqn' => $fqn, 'arquivo' => $this->arquivo, 'linha' => $ini,
            'visibilidade' => $vis, 'estatico' => $est, 'magico' => $mag, 'linha_fim' => $fim,
        ];
    }

    /** Propriedade de $this é o que o atacante controla ao serializar: é a aresta que interessa. */
    private function sobreOQue(Node $var): array
    {
        if ($var instanceof Node\Expr\PropertyFetch) {
            return ['propriedade', $var->name instanceof Node\Identifier ? $var->name->name : '{dinamico}'];
        }
        if ($var instanceof Node\Expr\Variable) {
            return ['variavel', is_string($var->name) ? $var->name : '{dinamico}'];
        }
        return ['expressao', null];
    }

    private function aresta(string $chamado, string $sobre, ?string $prop, int $linha): void
    {
        $this->chamadas[] = [
            'de_fqn' => $this->escopoAtual, 'nome_chamado' => $chamado, 'sobre' => $sobre,
            'propriedade' => $prop, 'arquivo' => $this->arquivo, 'linha' => $linha,
        ];
    }

    public function leaveNode(Node $no)
    {
        if ($no instanceof Node\Stmt\ClassLike) {
            $this->classeAtual = null;
            $this->escopoAtual = '{arquivo}';
        } elseif ($no instanceof Node\Stmt\ClassMethod || $no instanceof Node\Stmt\Function_) {
            $this->escopoAtual = $this->classeAtual ?? '{arquivo}';
        }
        return null;
    }
}

/**
 * Indexa $raiz: grava indice.jsonl e esqueleto.json em $saida e devolve o resumo.
 * - esqueleto: TODO arquivo das `fonte.caminhos` com extensão de `fonte.extensoes` (sem exclusão,
 *   como o rglob do antigo);
 * - índice: os mesmos arquivos menos os de `indice.ignorar` (substring de "/" + caminho relativo).
 */
function indexar(string $raiz, string $saida): array
{
    $extensoes = array_map('strval', (array) campo('fonte.extensoes', ['.php']));
    $ignorar = array_map('strval', (array) campo('indice.ignorar', []));
    $maxBytes = (int) campo('indice.max_bytes', 2_000_000);
    $sinks = [];
    foreach ((array) campo('indice.sinks_de_funcao', []) as $s) {
        $sinks[strtolower((string) $s)] = true;
    }
    $parser = (new ParserFactory())->createForNewestSupportedVersion();

    $arquivos = [];
    foreach ((array) campo('fonte.caminhos', []) as $c) {
        foreach (listar_arquivos($raiz, (string) $c) as $rel) {
            $arquivos[$rel] = true;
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
        $noEsqueleto = false;
        foreach ($extensoes as $e) {
            if (str_ends_with($rel, $e)) {
                $noEsqueleto = true;
            }
        }
        $ehPhp = strtolower(pathinfo($rel, PATHINFO_EXTENSION)) === 'php';
        if (!$noEsqueleto && !$ehPhp) {
            continue;
        }
        $bruto = @file_get_contents($raiz . '/' . $rel);
        if ($bruto === false) {
            $n['erros']++;
            $emitir(['t' => 'erro', 'arquivo' => $rel, 'erro' => 'ilegivel']);
            continue;
        }
        if ($noEsqueleto) {
            $ficha = ficha_estatica(texto_utf8($bruto));
            $ficha['tamanho'] = strlen($bruto);
            $esq[$rel] = $ficha;
        }
        if (!$ehPhp) {
            continue;
        }
        foreach ($ignorar as $ig) {
            if ($ig !== '' && str_contains('/' . $rel, $ig)) {
                continue 2;
            }
        }
        if (strlen($bruto) > $maxBytes) {
            $n['erros']++;
            $emitir(['t' => 'erro', 'arquivo' => $rel, 'erro' => 'grande demais']);
            continue;
        }
        $n['arquivos']++;
        $n['linhas'] += substr_count($bruto, "\n") + 1;
        try {
            $ast = $parser->parse($bruto);
            if ($ast === null) {
                $n['erros']++;
                $emitir(['t' => 'erro', 'arquivo' => $rel, 'erro' => 'ast nula']);
                continue;
            }
            $v = new VisitanteIndice($rel, $sinks);
            $tr = new NodeTraverser();
            $tr->addVisitor(new NameResolver());
            $tr->addVisitor($v);
            $tr->traverse($ast);
            foreach ($v->simbolos as $s) {
                if (($s['fqn'] ?? '') === '') {
                    continue;
                }
                $s['t'] = 'simbolo';
                $emitir($s);
                $n['simbolos']++;
            }
            foreach ($v->chamadas as $c) {
                if (($c['de_fqn'] ?? '') === '' || ($c['nome_chamado'] ?? '') === '') {
                    continue;
                }
                $c['t'] = 'chamada';
                $emitir($c);
                $n['chamadas']++;
            }
            unset($ast, $v, $tr);
        } catch (Throwable $e) {
            $n['erros']++;
            $emitir(['t' => 'erro', 'arquivo' => $rel, 'erro' => mb_substr($e->getMessage(), 0, 160)]);
        }
    }
    $emitir(['t' => 'resumo'] + $n);
    fclose($fIndice);
    rename($saida . '/indice.jsonl.tmp', $saida . '/indice.jsonl');
    gravar($saida . '/esqueleto.json', json_encode(['contrato' => CONTRATO, 'arquivos' => (object) $esq], FLAGS_JSON));
    return $n + ['no_esqueleto' => count($esq)];
}
