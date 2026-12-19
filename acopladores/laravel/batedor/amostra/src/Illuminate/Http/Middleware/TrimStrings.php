<?php

namespace Illuminate\Http\Middleware;

use Illuminate\Foundation\Http\Middleware\TransformsRequest;

class TrimStrings extends TransformsRequest
{
    protected function transform($key, $value)
    {
        return preg_replace('~^\s+|\s+$~u', '', $value);
    }
}
