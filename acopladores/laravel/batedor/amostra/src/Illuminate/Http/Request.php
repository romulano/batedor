<?php

namespace Illuminate\Http;

use Illuminate\Http\Concerns\InteractsWithInput;

class Request
{
    use InteractsWithInput, \Illuminate\Support\Traits\Macroable;

    public function input($key = null, $default = null)
    {
        return $_GET[$key] ?? $default;
    }
}
