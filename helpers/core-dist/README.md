# dagger-clients-core

The core client of the [Dagger](https://dagger.io) Python SDK. It is generated
for each Dagger release and requires `dagger-io` at the same version.

```shell
pip install dagger-clients-core
```

```python
import asyncio

import dagger
from dagger_clients.core import core


async def main():
    async with dagger.connection():
        print(await core().container().from_("alpine").with_exec(["echo", "hello"]).stdout())


asyncio.run(main())
```
