<?php

namespace Illuminate\Foundation\Configuration;

class Middleware
{
    protected $trustHosts = false;

    public function getGlobalMiddleware()
    {
        return array_values(array_filter([
            $this->trustHosts ? \Illuminate\Http\Middleware\TrustHosts::class : null,
            \Illuminate\Http\Middleware\TrimStrings::class,
        ]));
    }

    public function getMiddlewareGroups()
    {
        return [
            'web' => [\Illuminate\Session\Middleware\StartSession::class],
            'api' => [\Laravel\Sanctum\Http\Middleware\EnsureFrontendRequestsAreStateful::class],
        ];
    }

    protected function defaultAliases()
    {
        return ['auth' => \Illuminate\Auth\Middleware\Authenticate::class];
    }
}
