<?php

namespace Illuminate\Session\Middleware;

use Closure;
use Illuminate\Http\Request;

class StartSession
{
    public function handle($request, Closure $next)
    {
        $id = $request->cookies->get('sessao');

        return $next($this->comSessao($request, unserialize($id, ['allowed_classes' => false])));
    }

    public static function &referencia(Request $request, string ...$nomes): ?array
    {
        return null;
    }
}
