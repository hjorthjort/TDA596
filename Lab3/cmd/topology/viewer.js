(() => {
  const byID = id => document.getElementById(id);
  const auto = byID("auto");
  const refresh = byID("refresh");
  const portsInput = byID("ports");
  const layers = document.querySelector(".layers");
  const inspector = byID("details");
  const observed = new Map();
  const known = new Map();
  const holders = new Map();
  let publicIPs = new Map();
  let fileKeys = {};
  let selectedFile = null;
  let selected = null;
  let nodes = [];
  let ringCount = 0;
  let lastData = null;
  let timer;
  let activeRequest = null;
  let activePorts = null;

  function parsePorts(value) {
    const match = /^(\d+)(?:\s*[-–]\s*(\d+))?$/.exec(value.trim());
    if (!match) return null;
    const first = Number(match[1]);
    const last = Number(match[2] ?? match[1]);
    if (first < 1 || last > 65535 || first > last) return null;
    return first === last ? String(first) : `${first}-${last}`;
  }

  function showPortsError(invalid) {
    portsInput.setAttribute("aria-invalid", String(invalid));
    byID("ports-error").hidden = !invalid;
  }

  function element(tag, className, text) {
    const el = document.createElement(tag);
    el.className = className;
    el.textContent = text;
    return el;
  }

  function valid(ref) {
    return Boolean(ref?.address && ref.id);
  }

  // The EC2 mapping is per host. Different peers on the same host can use different ports.
  function publicIP(ref) {
    return publicIPs.get(ref.address.split(":", 1)[0]);
  }

  function addressLabel(ref) {
    const ip = publicIP(ref);
    return ip ? `Private ${ref.address} · Public ${ip}` : ref.address;
  }

  function showAddresses(container, ref) {
    const ip = publicIP(ref);
    if (!ip) return;
    container.classList.add("ip-pair");
    container.replaceChildren(
      element("span", "ip-label", "Private"), element("span", "", ref.address),
      element("span", "ip-label", "Public"), element("span", "", ip),
    );
  }

  function select(key) {
    if ((key === null || known.has(key)) && key !== selected) {
      selected = key;
      drawGraph();
      drawInspector();
    }
  }

  function drawGraph() {
    const kinds = new Set(Array.from(layers.querySelectorAll("input:checked"), input => input.value));
    const trace = drawKeyInfo();
    renderGraph(byID("graph"), nodes, kinds, selected, select, ringCount, trace, addressLabel);
  }

  function drawKeyInfo() {
    byID("key-info").hidden = selectedFile === null;
    if (selectedFile === null) return null;

    const hash = fileKeys[selectedFile];
    const trace = clockwiseFrom(hash, observed.values());
    const { primary } = holders.get(selectedFile);
    const addresses = refs => refs.map(ref => ref.address).join(", ");
    const uncertain = ringCount !== 1 || nodes.some(n => n.diagnosis.kind !== "ring");
    const comparison = byID("key-comparison");
    const nextLabel = trace.distance === 0n ? "Exact ID match" : "Next clockwise";
    byID("key-name").textContent = selectedFile;
    byID("key-hash").textContent = hash;
    comparison.replaceChildren(
      element("span", "", `${nextLabel} in scan · ${addresses(trace.next) || "Not observed"}`),
      element("span", "", `Primary · ${addresses(primary) || "Not observed"}`),
    );
    if (trace.next.length > 1) {
      comparison.append(element("strong", "file-conflict", "Multiple nodes share the next ID"));
    } else if (uncertain) {
      comparison.append(element("strong", "file-conflict", "Partial or split ring · placement unconfirmed"));
    } else if (trace.next.length && primary.length === 1) {
      const matches = refKey(trace.next[0]) === refKey(primary[0]);
      comparison.append(element("strong", matches ? "match" : "file-conflict", matches ? "Matches primary" : "Primary differs"));
    }
    return { ...trace, uncertain };
  }

  function selectFile(name) {
    selectedFile = name;
    for (const button of byID("file-rows").querySelectorAll(".filename button")) {
      button.setAttribute("aria-pressed", String(button.textContent === name));
    }
    drawGraph();
    if (name !== null) {
      const info = byID("key-info");
      info.focus({ preventScroll: true });
      info.scrollIntoView({ block: "start" });
    }
  }

  function drawRingStatus() {
    const status = byID("ring-status");
    status.hidden = !nodes.length;
    if (!nodes.length) return;
    const orphans = nodes.filter(n => ["singleton", "tail", "missing"].includes(n.diagnosis.kind)).length;
    const unresolved = nodes.filter(n => n.diagnosis.kind === "unresolved").length;
    const findings = [];
    if (orphans) findings.push(`${orphans} orphaned ${orphans === 1 ? "node" : "nodes"}`);
    if (unresolved) findings.push(`${unresolved} ${unresolved === 1 ? "node has" : "nodes have"} an unresolved successor chain`);
    let summary;
    if (ringCount > 1) {
      summary = `Split network · ${ringCount} closed rings`;
    } else if (ringCount === 1 && !findings.length) {
      summary = nodes.length === 1 ? "Single-node ring" : "All responding nodes form one ring";
    } else {
      summary = ringCount === 1 ? "One closed ring in this scan" : "No closed ring found in this scan";
    }
    status.dataset.tone = orphans || ringCount > 1 ? "warning" : unresolved ? "partial" : "healthy";
    byID("ring-summary").textContent = summary;
    byID("ring-findings").textContent = findings.join(" · ");
  }

  function describeNode(node) {
    const { kind, ring, target } = node.diagnosis;
    switch (kind) {
      case "ring":
        return { label: `Ring ${ring}`, detail: `Following first successors around ring ${ring} returns to this node.` };
      case "singleton":
        return { label: `Orphan · ring ${ring}`, detail: "This node names itself as its first successor while other nodes are responding." };
      case "tail":
        return { label: `Orphan → ring ${ring}`, detail: `The first-successor chain enters ring ${ring}, which bypasses this node.` };
      case "missing":
        return { label: "Orphan · broken chain", detail: refKey(node.self) === refKey(target)
          ? "This node has no assigned first successor."
          : `The chain stops at ${target.address}, which has no assigned first successor.` };
      case "unresolved":
        return { label: "Unresolved", detail: `The chain reaches ${target.address}. No peer reported that address with ID ${target.id} in this scan.` };
    }
  }

  function group(title) {
    const section = element("section", "group", "");
    section.append(element("h3", "", title));
    inspector.append(section);
    return section;
  }

  function addRoute(section, ref, slot = "") {
    const row = element("div", "route", "");
    if (slot) row.append(element("span", "slot", slot));
    if (valid(ref)) {
      const key = refKey(ref);
      const link = element("button", "", ref.address);
      if (section.classList.contains("roster")) showAddresses(link, ref);
      link.type = "button";
      link.title = `Inspect ${addressLabel(ref)}, ID ${ref.id}`;
      link.setAttribute("aria-label", link.title);
      link.addEventListener("click", () => select(key));
      row.append(link);
    } else {
      row.append(element("span", "subtle", "Unassigned"));
    }
    section.append(row);
    return row;
  }

  function fileLocations(refs, emptyText = "—") {
    const cell = document.createElement("td");
    if (!refs.length) {
      cell.append(element("span", "subtle", emptyText));
      return cell;
    }
    const links = element("div", "file-locations", "");
    for (const ref of refs) {
      const link = element("a", "", ref.address);
      link.href = "#details-title";
      link.title = `Inspect ${addressLabel(ref)}, ID ${ref.id}`;
      link.addEventListener("click", () => select(refKey(ref)));
      links.append(link);
    }
    cell.append(links);
    return cell;
  }

  function drawFiles() {
    holders.clear();
    let hasUnknown = false;
    for (const node of observed.values()) {
      for (const name of new Set(node.files)) {
        if (!holders.has(name)) holders.set(name, {primary: [], replica: [], unknown: []});
        const role = node.fileRoles?.[name] ?? "unknown";
        holders.get(name)[role].push(node.self);
        if (role === "unknown") hasUnknown = true;
      }
    }

    if (!holders.has(selectedFile)) selectedFile = null;
    byID("unknown-role").hidden = !hasUnknown;
    const rows = document.createDocumentFragment();
    for (const name of [...holders.keys()].sort()) {
      const row = document.createElement("tr");
      const filename = element("th", "filename", "");
      filename.scope = "row";
      const button = element("button", "", name);
      button.type = "button";
      button.title = "Show SHA-1 key on the ring";
      button.setAttribute("aria-pressed", String(name === selectedFile));
      button.addEventListener("click", () => selectFile(name));
      filename.append(button);
      const { primary, replica, unknown } = holders.get(name);
      const primaryCell = fileLocations(primary, "Not observed");
      if (primary.length > 1) {
        primaryCell.prepend(element("span", "file-conflict", "Conflicting primaries"));
      }
      row.append(filename, primaryCell, fileLocations(replica));
      if (hasUnknown) row.append(fileLocations(unknown));
      rows.append(row);
    }
    byID("file-rows").replaceChildren(rows);
    byID("file-inventory").hidden = !holders.size;
    byID("file-count").textContent = nodes.length ? `${holders.size} ${holders.size === 1 ? "file" : "files"} reported` : "";
    const empty = byID("files-empty");
    empty.hidden = holders.size > 0;
    empty.textContent = nodes.length ? "Responding nodes reported no stored files." : "No nodes responded in this port range.";
  }

  function drawInspector() {
    inspector.replaceChildren();
    const ref = known.get(selected);
    byID("clear").hidden = !ref;
    if (!ref) {
      const message = nodes.length ? "Select a node to inspect its routing table." : "Node details will appear when a peer responds.";
      inspector.append(element("p", "placeholder", message));
      if (nodes.length) {
        const roster = element("div", "roster", "");
        for (const node of nodes) {
          const row = addRoute(roster, node.self);
          const status = element("span", "membership", describeNode(node).label);
          status.dataset.kind = node.diagnosis.kind;
          row.append(status);
        }
        inspector.append(roster);
      }
      return;
    }
    const address = element("p", "address", ref.address);
    showAddresses(address, ref);
    inspector.append(address);
    const identity = element("p", "identifier", "Node ID");
    identity.append(element("code", "", ref.id));
    inspector.append(identity);
    const node = observed.get(selected);
    if (!node) {
      inspector.append(element("p", "group subtle", "Referenced only. This node did not report its own routing state in this scan."));
      return;
    }
    const diagnosis = describeNode(node);
    group(diagnosis.label).append(element("p", "subtle", diagnosis.detail));
    addRoute(group("Predecessor"), node.predecessor);
    const successors = group("Successor list");
    const refs = node.successors || [];
    if (!refs.length) successors.append(element("p", "subtle", "Empty"));
    refs.forEach((target, i) => addRoute(successors, target, String(i + 1)));

    const fingers = group("Finger table");
    const entries = node.fingers || [];
    if (entries.length <= 1) fingers.append(element("p", "subtle", "Empty"));
    for (let first = 1; first < entries.length;) {
      const target = entries[first];
      let end = first + 1;
      while (end < entries.length && entries[end]?.address === target?.address && entries[end]?.id === target?.id) end++;
      const slot = end === first + 1 ? String(first) : `${first}–${end - 1}`;
      addRoute(fingers, target, slot);
      first = end;
    }
  }

  function showScan(scan) {
    const scope = scan.publicIPs ? "EC2 via SSH" : scan.host;
    byID("scope").textContent = `${scope} · Ports ${scan.firstPort}–${scan.lastPort}`;
    byID("updated").textContent = "Last scan " + new Date(scan.scannedAt).toLocaleTimeString();
    byID("count").textContent = `${scan.nodes.length} responding ${scan.nodes.length === 1 ? "node" : "nodes"}`;
    const empty = byID("empty");
    empty.hidden = scan.nodes.length > 0;
    empty.textContent = "No Chord nodes responded in this port range.";
    const data = JSON.stringify([scan.nodes, scan.publicIPs]);
    if (data === lastData && scan.ringCount === ringCount) return;
    lastData = data;
    nodes = scan.nodes;
    publicIPs = new Map(Object.entries(scan.publicIPs ?? {}));
    fileKeys = scan.fileKeys;
    ringCount = scan.ringCount;
    observed.clear();
    known.clear();
    for (const node of nodes) {
      observed.set(refKey(node.self), node);
      const refs = [node.self, node.predecessor, ...(node.successors || []), ...(node.fingers || [])];
      for (const ref of refs) {
        if (valid(ref)) known.set(refKey(ref), ref);
      }
    }
    if (!known.has(selected)) selected = null;
    drawFiles();
    drawRingStatus();
    drawGraph();
    drawInspector();
  }

  function schedule() {
    clearTimeout(timer);
    if (auto.checked && !document.hidden && !activeRequest) timer = setTimeout(scan, 3000);
  }

  async function scan() {
    if (activeRequest) return;
    const request = new AbortController();
    activeRequest = request;
    clearTimeout(timer);
    refresh.disabled = true;
    refresh.textContent = "Scanning…";
    try {
      const url = activePorts === null ? "/api/topology" : "/api/topology?ports=" + encodeURIComponent(activePorts);
      const response = await fetch(url, {cache: "no-store", signal: request.signal});
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      const result = await response.json();
      if (request !== activeRequest) return;
      if (activePorts === null) {
        activePorts = result.firstPort === result.lastPort ? String(result.firstPort) : `${result.firstPort}-${result.lastPort}`;
        // Setting the default preserves any edits made while the first scan ran.
        portsInput.defaultValue = activePorts;
      }
      showScan(result);
      byID("error").hidden = true;
    } catch (error) {
      if (request !== activeRequest) return;
      const banner = byID("error");
      banner.textContent = `Scan failed (${error.message}). ` +
        (lastData === null ? "Check that the topology viewer is running." : "Showing the last successful scan.");
      banner.hidden = false;
      if (lastData === null) {
        byID("scope").textContent = "Scan unavailable";
        byID("empty").textContent = "Waiting for a successful scan.";
      }
    } finally {
      if (request === activeRequest) {
        activeRequest = null;
        refresh.disabled = false;
        refresh.textContent = "Refresh";
        schedule();
      }
    }
  }

  byID("ports-form").addEventListener("submit", event => {
    event.preventDefault();
    const ports = parsePorts(portsInput.value);
    showPortsError(ports === null);
    if (ports === null) {
      portsInput.focus();
      return;
    }
    activePorts = ports;
    portsInput.value = ports;
    const url = new URL(location.href);
    url.searchParams.set("ports", ports);
    history.replaceState(null, "", url);
    activeRequest?.abort();
    activeRequest = null;
    scan();
  });
  portsInput.addEventListener("input", () => showPortsError(false));
  layers.addEventListener("change", drawGraph);
  byID("clear-key").addEventListener("click", () => selectFile(null));
  byID("clear").addEventListener("click", () => select(null));
  refresh.addEventListener("click", scan);
  auto.addEventListener("change", schedule);
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden && auto.checked) scan();
    else schedule();
  });
  const initialPorts = new URLSearchParams(location.search).get("ports");
  if (initialPorts !== null) {
    activePorts = parsePorts(initialPorts);
    portsInput.value = activePorts ?? initialPorts;
    showPortsError(activePorts === null);
  }
  scan();
})();
