# Chord distributed text-file store (Go)

This is a compact, single-process-per-peer implementation of the **basic part** of the supplied Chord assignment. It uses only the Go standard library.

## Build

```sh
go build -o chord .
```

## Start a ring

On the first machine/terminal:

```sh
./chord -a 128.8.126.63 -p 4170 --ts 1000 --tff 300 --tcp 1000 -r 4
```

Join from a second terminal:

```sh
./chord -a 128.8.126.63 -p 4171 --ja 128.8.126.63 --jp 4170 --ts 1000 --tff 300 --tcp 1000 -r 4
```

For different machines, use reachable interface IP addresses instead of `128.8.126.63`, and allow peer-to-peer TCP traffic on the chosen ports.

## Commands

At each peer's prompt:

```text
StoreFile ./Hello.txt
Lookup Hello.txt
PrintState
Quit
```

`StoreFile` uses the local file's basename as its key/name. `Lookup` takes that same filename. The file contents are sent to the node responsible for SHA-1(filename).

## Notes and limitations

- Node identifiers and file keys are 160-bit SHA-1 values. `-i` accepts a decimal integer, a 40-character hexadecimal value, or a `0x`-prefixed hexadecimal value.
- The finger table has 160 entries and is indexed from 1 through 160. The implementation refreshes one finger per `--tff` tick.
- The successor list is maintained up to `-r` entries. The maintenance routines are periodic and network calls use timeouts.
- This is a teaching/reference implementation, not a production DHT. It does not implement TLS, peer authentication, authorization, encrypted file storage, replicated file data, graceful key handoff, or adversarial-node defenses. The supplied assignment excerpt does not define those security requirements.
- As with the assignment's stated consistency condition, a file can be lost if its owning node dies. There is no replication or persistent on-disk storage in this basic version; stored files are held in memory.
- Concurrent joins, partitions, simultaneous failures, and ring-repair corner cases require testing and may need further work for full correctness under demanding failure scenarios.
