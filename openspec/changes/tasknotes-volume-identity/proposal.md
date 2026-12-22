## Why
A pre-existing Docker volume may have a different numeric owner than the bridge image.
## What Changes
Support PUID/PGID, initialize the dedicated bridge data volume and drop privileges before synchronization or health probes.
