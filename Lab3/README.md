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

To start just the viewer from `Lab3`, use a ring size of zero. It initially scans ports 4170–4180. Set `FIRST_PORT` to move that window or edit **Port range** in the viewer.

```sh
./run-ring.sh 0
```

You can also run the viewer directly with an explicit range.

```sh
go run ./cmd/topology -ports 4170-4180
```

Open [the viewer on port 8080](http://127.0.0.1:8080). It reads `GetState` from each port in the inclusive range on `127.0.0.1`. Use `-host` if the nodes listen on a different IP, or `-web-port` if 8080 is busy.

To include a peer you started manually, edit **Port range** and choose **Apply**. For example, extend `4170-4174` to `4170-4175` to include a new peer on port 4175. You can also enter a single port. The viewer scans immediately, then uses that range for refreshes. The tab’s URL keeps the range across reloads.

Each dot sits at its node’s ID on the 2¹⁶⁰-position Chord ring. Zero is at the top and IDs increase clockwise, so ID 2¹⁵⁹ is halfway around, at the bottom. Nearby IDs can share a pixel. Each port label connects to its dot and can be selected individually.

An arrow from A to B means A lists B as a routing target. The initial view shows each node's first successor. Toggle predecessors, backup successors, or fingers to inspect those pointers, and select a node to see its routing table. A dashed node outline marks a referenced peer that did not report its own state in this scan, including peers outside the chosen range.

The page refreshes three seconds after each scan while visible. Pause auto-refresh to inspect a snapshot, or refresh manually to see how the ring changes after a join or departure.

The **Stored files** table groups each file’s copies by **Primary** and **Replicas**. Select an address to inspect the node. A holder is primary when the filename’s SHA-1 key falls in its reported range `(predecessor, self]`. A single-node ring owns every key.

Select a **filename** to mark its SHA-1 key with an orange diamond on the ring. The orange arc runs clockwise to the first responding node at or after the key, wrapping past zero when needed. The viewer compares that node with the listed primary. An exact match places the diamond around the node itself. During a partial scan or a split, the dashed arc shows the next visible node and the placement stays unconfirmed. Select **Clear key** to remove the overlay.

The table includes only holders that responded in the selected port range. **Not observed** means no visible holder claimed the key. **Unknown role** lists holders whose ownership range is unavailable. **Conflicting primaries** flags overlapping claims, which can occur during stabilization or a split.

### Reading ring diagnostics

The viewer follows each responding node’s **first successor**. A **split network** means those pointers form two or more closed rings in the same scan. Each ring gets a number so you can identify its members even when finger-table or backup links cross between rings.

A node is marked **Orphan** when its successor chain enters a ring that bypasses it, ends at a peer with no first successor, or points only to itself while other peers are present. A lone responding peer that points to itself forms a valid single-node ring. **Unresolved** means the chain reaches a peer whose address and ID were not observed together in this scan. This can happen when the port range covers only part of the ring.

Select a port to see the reason for its status. The next scan recomputes membership, so you can watch transient orphans rejoin during stabilization.

## Run an interactive ring on EC2

For the [grading demonstration](instructions.pdf#page=7), run this from `Lab3` and keep the launcher open.

```sh
./run-ring.sh --cloud --manual 8
```

This prepares all eight machines and starts the topology viewer with **zero Chord nodes**.

1. Paste the printed attach command into a second terminal. The eight tmux panes open at remote shell prompts.
2. In **any one pane**, run `./start.sh --create` to create the ring. Wait for the Chord prompt and check `PrintState`.
3. Run `./start.sh` in one more pane at a time. Wait for each join to finish before starting the next. The viewer shows the ring grow.
4. To demonstrate a crash, press **Ctrl-C in a peer’s pane**. Run `./start.sh` there again to rejoin through a surviving peer. This also works for the first peer.

All machines get the same `start.sh`. Each reads its own address, port and list of other peers from `.lab3-peer`. `FIRST_PORT` sets the beginning of the port range. You can start the panes in any order. For automatic startup, use `./run-ring.sh --cloud 8` without `--manual`. The launcher starts peers in port order with `JOIN_DELAY` seconds between joins and prints the attach command after the last join.

### Cloud setup

The scripts select running instances with a **Name** tag matching `chord-node*` in `us-east-1`. They sort by instance ID, use the first eight for this example and stop before uploading if too few match. Keep the matching set stable during the experiment.

Each new cloud ring starts with empty storage. Before uploading, the launcher removes databases, logs and binaries left by inactive Chord deployments on the selected hosts. It leaves active Screen sessions and unrelated files alone. Viewer-only runs, churn and file checks skip this cleanup.

- On your laptop, install Go, the AWS CLI, OpenSSH and tmux. The AWS CLI needs permission to describe instances.
- Use Linux ARM64 or x86-64 hosts with Bash, GNU Screen, `tar` and `timeout` installed. SSH defaults to `ec2-user` with `~/.ssh/tda596-aws.pem`. Each host needs a public IPv4 address for SSH and a private IPv4 address reachable by the other hosts.
- On hosts with `dnf` and passwordless sudo, run `INSTALL_SCREEN=1 ./run-ring.sh --cloud --manual 8` to install GNU Screen wherever it is missing. It stays installed after cleanup.
- Allow SSH from your laptop and TCP **4170–4177** between instances for eight peers. Keep the RPC ports private. The viewer runs locally and uses SSH port forwarding through the first host.

The launcher builds the Linux executable locally and uploads it to each host. Each peer runs in GNU Screen. The attach command opens one tiled tmux window with an SSH pane per peer, labeled `peer-4170`, `peer-4171`, and so on. Type `PrintState`, `Lookup <filename>` or `Quit` at a peer’s prompt. Paths for `StoreFile` are on that remote host.

The launcher copies `Lab3/testfiles/` to every host. At any Chord prompt, run `StoreFile testfiles/foo.txt`. From another peer, run `Lookup foo.txt` to read the stored contents. Uploading the directory alone leaves the ring empty.

After a successful `Quit`, the pane stays open at an interactive shell on the same EC2 host. Type `exit` at the shell prompt to close the SSH connection and pane.

The viewer’s node list and details show each peer’s **private** Chord address and **public** SSH IP. The same addresses appear in tmux. If a pane is too narrow for both, select it to read the full addresses in the status bar.

Press **Ctrl-B** followed by an **arrow key** to move between panes. **Ctrl-B z** toggles zoom on the selected pane. **Ctrl-B d** detaches from tmux and leaves the ring running. Run the printed command again to reconnect or combine an existing set of peer windows into one grid. **Ctrl-C in the launcher** stops the viewer and this run’s Screen sessions and removes their temporary data. The EC2 instances stay running.

Use the same settings for the other scripts in separate terminals.

```sh
./push-files.sh --cloud 20
./churn.sh --cloud 3 12
```

The file check and churn find a reachable peer even when the Chord process on port 4170 is stopped. Churn uses one extra port per slot on the first three hosts in this example. Allow TCP **4180–4182** between hosts and extend the viewer range to `4170-4182`. Stopping churn removes only its extra peers. `./run-ring.sh --cloud 0` opens just the viewer and forwards one port per matching host, up to 11.

Override `AWS_REGION`, `CLOUD_NAME` (the Name tag pattern), `SSH_USER` or `KEYFILE` as needed. Use `KEYFILE=-` for your SSH agent or SSH config. The same port and timing settings work locally and in the cloud.

### Stop and restart one EC2 peer

**Keep `run-ring.sh` running.** In the peer’s tmux pane, type `Quit` to hand off its files and leave the ring. If you see `Quit error`, wait for the ring to stabilize and retry. To simulate a crash, press **Ctrl-C in the peer’s pane** instead. Pressing Ctrl-C in the launcher stops the entire ring.

After `Quit`, run this in the same pane’s shell to restart the peer and return to the Chord prompt.

```sh
./start.sh
```

Each cloud deployment installs this helper in the peer directory. It reuses the original private IP, port, storage and Screen session name. It tries the other deployed peers in order, so even the original bootstrap peer can rejoin. If the peer is already running, the helper attaches to it.

`./start.sh` refuses to create another ring when it cannot reach a survivor. If **all peers have stopped**, run `./start.sh --create` in any one pane, then `./start.sh` in each remaining pane. This reuses the deployment’s storage. A fresh deployment starts with empty storage.

If you closed the pane, SSH back into that instance using its public IP and run `~/chord-ABC123/peer/start.sh`. Replace `chord-ABC123` with the session name from the launcher’s printed attach command.

```sh
ssh -i ~/.ssh/tda596-aws.pem ec2-user@PUBLIC_IP
```

To restart manually, run `ls -d ~/chord-*/` on the instance and find the session directory. Use the restarting peer’s original private IP and port for `-a` and `-p`, and **any surviving peer’s** private IP and port for `-ja` and `-jp`.

```sh
cd ~/chord-ABC123/peer
screen -c /dev/null -dmS chord-ABC123-4173 ../chord \
    -a 10.0.0.4 -p 4173 -ja 10.0.0.1 -jp 4170
```

Keep the Screen name in the form `<session>-<port>` so the launcher can find it. In the original pane, run `screen -r chord-ABC123-4173` to return to the Chord prompt. If you used a separate SSH connection, type `exit` and rerun the printed attach command on your laptop to restore the missing pane. Use `PrintState` to check that the peer rejoined.

## Test file placement and node failures

Start `./run-ring.sh 5` and wait for the ring to stabilize. Run either script from another terminal in `Lab3`. Both use an existing peer at `127.0.0.1:4170`. Set `FIRST_PORT` to use a different local peer.

```sh
./push-files.sh 20
```

This generates 20 text files with random names and contents, stores them through `StoreFile`, then looks up each file and checks its contents. It prints each verified filename and owner and exits with an error if any check fails. The default is 10 files. The temporary source files are cleaned up after the run. The network copies appear under **Stored files** in the viewer.

```sh
./churn.sh 5
```

In the viewer, set **Port range** to `4170-4184` to include the five extra ports. Every five seconds the script randomly starts a peer on an available slot or abruptly kills one of its own peers with `SIGKILL`. Each new peer gets a random 160-bit ID and empty storage, even when it reuses a port. Press Ctrl-C to stop the extra peers and remove their temporary data.

The first extra port defaults to `FIRST_PORT + 10`. Choose an unused range with `CHURN_PORT`, change the interval with `CHURN_DELAY`, and pass a second argument to limit the number of changes. For example, this runs 12 changes across three slots on ports 4200–4202.

```sh
CHURN_PORT=4200 CHURN_DELAY=2 ./churn.sh 3 12
```

If the ring rejects a join, the script waits two seconds and retries up to twice. After three rejected attempts, a fixed-length run exits with an error and a continuous run moves on to the next random change.

## Commands

At each peer's prompt:

```text
StoreFile ./Hello.txt
Lookup Hello.txt
PrintState
Quit
```

`StoreFile` uses the local file's basename as its key/name. `Lookup` takes that same filename. The file contents are sent to the node responsible for SHA-1(filename).

`PrintState` lists the peer's **Owned files** and **Replicated files** separately, each in alphabetical order. If a peer in a multi-node ring loses its predecessor, it lists local files under **Files with unknown ownership** until it learns its new predecessor.

## Notes and limitations

- Node identifiers and file keys are 160-bit SHA-1 values. `-i` accepts a decimal integer, a 40-character hexadecimal value, or a `0x`-prefixed hexadecimal value.
- The finger table has 160 entries and is indexed from 1 through 160. The implementation refreshes one finger per `--tff` tick.
- The successor list is maintained up to `-r` entries. The maintenance routines are periodic and network calls use timeouts.
- On join, the new owner copies files in `(predecessor, self]` from its successor. If the successor's files or predecessor change during the copy, the join retries up to three attempts.
- `StoreFile` copies the file to its owner and attempts to replicate it to the owner's successors. Stabilization copies primary files to new successors and retries failed copies. `Quit` waits for the immediate successor to have the primary files. A failed handoff returns to the prompt so you can retry.
- This is a teaching/reference implementation, not a production DHT. It does not implement TLS, peer authentication, authorization, encrypted file storage, or adversarial-node defenses. The supplied assignment excerpt does not define those security requirements.
- Each node stores files by basename in `db-<ID>` under its working directory. Use names distinct on the local filesystem. Restart with the same ID and working directory to recover the files. Clear the local `db-*` directories before starting a fresh ring.
- Concurrent joins, partitions, simultaneous failures, and ring-repair corner cases require testing and may need further work for full correctness under demanding failure scenarios.
