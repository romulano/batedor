<?php

namespace Illuminate\Http\Concerns;

trait InteractsWithInput
{
    public function header($key = null)
    {
        return $this->retrieveItem('headers', $key);
    }
}
