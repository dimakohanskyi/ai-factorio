# Stores

One folder per project: its settings, tickets and history. Make one with:

```bash
./bin/factory init <name> --repo <path to your checkout>
```

Git ignores everything here except this file. `git clean -xdf`, or deleting the factory folder, removes your stores.
To back one up, copy its folder or make it a git repository of its own.
