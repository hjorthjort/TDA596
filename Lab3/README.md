# Chord distributed text-file store (Go)

This is a compact, single-process-per-peer implementation of the **basic part** of the supplied Chord assignment. It uses only the Go standard library.

## Build

```sh
go build -o chord .
```

## Start a ring

On the first machine/terminal:

```sh
./chord -a $IP -p 4170 --ts 1000 --tff 300 --tcp 1000 -r 4
```

Join from a second terminal:

```sh
./chord -a $IP -p 4171 --ja $IP --jp 4170 --ts 1000 --tff 300 --tcp 1000 -r 4
```

For different machines, use reachable interface IP addresses instead of `$IP`, and allow peer-to-peer TCP traffic on the chosen ports.

## View the running topology

To watch a local ring form, run this from `Lab3` and open the URL it prints.

```sh
./run-ring.sh 5
```

The viewer starts first. The script creates one peer, then adds a peer every four seconds until the ring reaches the requested size. To watch the routing arrows settle after each join, increase the delay with `JOIN_DELAY=8 ./run-ring.sh 5`. Use `JOIN_DELAY=0` for back-to-back joins. Once all peers have started, you can run `kill <peer-pid>` in another terminal to watch the remaining peers stabilize. Press Ctrl-C in the launcher's terminal to stop the experiment.

Peers use consecutive loopback ports starting at 4170, and the viewer uses port 8080. To choose another range and let the viewer pick an available port, run `FIRST_PORT=5000 WEB_PORT=0 ./run-ring.sh 5`.

To inspect nodes you have already started, run the viewer by itself from `Lab3`.

```sh
go run ./cmd/topology -ports 4170-4180
```

Open [the viewer on port 8080](http://127.0.0.1:8080). It reads `GetState` from each port in the inclusive range on `127.0.0.1`. Use `-host` if the nodes listen on a different IP, or `-web-port` if 8080 is busy.

To include a peer you started manually, edit **Port range** and choose **Apply**. For example, extend `4170-4174` to `4170-4175` to include a new peer on port 4175. You can also enter a single port. The viewer scans immediately, then uses that range for refreshes. The tab’s URL keeps the range across reloads.

Each dot sits at its node’s ID on the 2¹⁶⁰-position Chord ring. Zero is at the top and IDs increase clockwise, so ID 2¹⁵⁹ is halfway around, at the bottom. Nearby IDs can share a pixel. Each port label connects to its dot and can be selected individually.

An arrow from A to B means A lists B as a routing target. The initial view shows each node's first successor. Toggle predecessors, backup successors, or fingers to inspect those pointers, and select a node to see its routing table. A dashed node outline marks a referenced peer that did not report its own state in this scan, including peers outside the chosen range.

The page refreshes three seconds after each scan while visible. Pause auto-refresh to inspect a snapshot, or refresh manually to see how the ring changes after a join or departure.

The **Stored files** table lists each filename once and shows the addresses of all responding nodes that report storing it, including copies on multiple peers. Select an address to inspect that node. Changing the port range also changes which peers contribute to the table.

### Reading ring diagnostics

The viewer follows each responding node’s **first successor**. A **split network** means those pointers form two or more closed rings in the same scan. Each ring gets a number so you can identify its members even when finger-table or backup links cross between rings.

A node is marked **Orphan** when its successor chain enters a ring that bypasses it, ends at a peer with no first successor, or points only to itself while other peers are present. A lone responding peer that points to itself forms a valid single-node ring. **Unresolved** means the chain reaches a peer whose address and ID were not observed together in this scan. This can happen when the port range covers only part of the ring.

Select a port to see the reason for its status. The next scan recomputes membership, so you can watch transient orphans rejoin during stabilization.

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
- On join, the new owner copies files in `(predecessor, self]` from its successor. If the successor's files or predecessor change during the copy, the join retries up to three attempts.
- `StoreFile` copies the file to its owner and attempts to replicate it to the owner's successors. Stabilization copies primary files to new successors and retries failed copies. `Quit` waits for the immediate successor to have the primary files. A failed handoff returns to the prompt so you can retry.
- This is a teaching/reference implementation, not a production DHT. It does not implement TLS, peer authentication, authorization, encrypted file storage, or adversarial-node defenses. The supplied assignment excerpt does not define those security requirements.
- Each node stores files by basename in `db-<ID>` under its working directory. Use names distinct on the local filesystem. Restart with the same ID and working directory to recover the files. Clear the local `db-*` directories before starting a fresh ring.
- Concurrent joins, partitions, simultaneous failures, and ring-repair corner cases require testing and may need further work for full correctness under demanding failure scenarios.
