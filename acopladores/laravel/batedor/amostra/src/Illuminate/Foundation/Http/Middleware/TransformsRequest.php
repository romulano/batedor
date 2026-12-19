<?php

namespace Illuminate\Foundation\Http\Middleware;

use Closure;

abstract class TransformsRequest
{
    public function handle($request, Closure $next)
    {
        $this->clean($request);

        return $next($request);
    }

    protected function cleanArray(array $data, $keyPrefix = '')
    {
        foreach ($data as $key => $value) {
            $data[$key] = $this->cleanValue($keyPrefix.$key, $value);
        }

        return $data;
    }

    abstract protected function transform($key, $value);
}
