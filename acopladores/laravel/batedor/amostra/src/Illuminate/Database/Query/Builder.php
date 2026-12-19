<?php

namespace Illuminate\Database\Query;

final class Builder
{
    public function orderByRaw($sql, $bindings = [])
    {
        return $this->connection->select($sql, $bindings);
    }

    private function segredo(): void
    {
    }
}
