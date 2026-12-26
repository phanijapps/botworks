# Worker API bindings

`task codegen` generates this package from connector-worker operations in
`contracts/openapi.yaml`. Only the dedicated loopback worker listener uses
the server binding. Keep handwritten behavior outside the generated file.
