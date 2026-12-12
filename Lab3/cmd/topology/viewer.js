(() => {
  const byID = id => document.getElementById(id);
  const auto = byID("auto");
  const refresh = byID("refresh");
  const layers = document.querySelector(".layers");
  const inspector = byID("details");
  const observed = new Map();
  const known = new Map();
  let selected = null;
  let nodes = [];
  let ringCount = 0;
  let lastData = null;
  let timer;
  let scanning = false;

  function element(tag, className, text) {
    const el = document.createElement(tag);
    el.className = className;
    el.textContent = text;
    return el;
  }

  function valid(ref) {
    return Boolean(ref?.address && ref.id);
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
    renderGraph(byID("graph"), nodes, kinds, selected, select, ringCount);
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
      link.type = "button";
      link.title = ref.id;
      link.setAttribute("aria-label", `Inspect ${ref.address}, ID ${ref.id}`);
      link.addEventListener("click", () => select(key));
      row.append(link);
    } else {
      row.append(element("span", "subtle", "Unassigned"));
    }
    section.append(row);
    return row;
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
    inspector.append(element("p", "address", ref.address));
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
    byID("scope").textContent = `${scan.host} · Ports ${scan.firstPort}–${scan.lastPort}`;
    byID("updated").textContent = "Last scan " + new Date(scan.scannedAt).toLocaleTimeString();
    byID("count").textContent = `${scan.nodes.length} responding ${scan.nodes.length === 1 ? "node" : "nodes"}`;
    const empty = byID("empty");
    empty.hidden = scan.nodes.length > 0;
    empty.textContent = "No Chord nodes responded in this port range.";
    const data = JSON.stringify(scan.nodes);
    if (data === lastData && scan.ringCount === ringCount) return;
    lastData = data;
    nodes = scan.nodes;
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
    drawRingStatus();
    drawGraph();
    drawInspector();
  }

  function schedule() {
    clearTimeout(timer);
    if (auto.checked && !document.hidden && !scanning) timer = setTimeout(scan, 3000);
  }

  async function scan() {
    if (scanning) return;
    scanning = true;
    clearTimeout(timer);
    refresh.disabled = true;
    refresh.textContent = "Scanning…";
    try {
      const response = await fetch("/api/topology", {cache: "no-store"});
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      showScan(await response.json());
      byID("error").hidden = true;
    } catch (error) {
      const banner = byID("error");
      banner.textContent = `Scan failed (${error.message}). ` +
        (lastData === null ? "Check that the topology viewer is running." : "Showing the last successful scan.");
      banner.hidden = false;
      if (lastData === null) {
        byID("scope").textContent = "Scan unavailable";
        byID("empty").textContent = "Waiting for a successful scan.";
      }
    } finally {
      scanning = false;
      refresh.disabled = false;
      refresh.textContent = "Refresh";
      schedule();
    }
  }

  layers.addEventListener("change", drawGraph);
  byID("clear").addEventListener("click", () => select(null));
  refresh.addEventListener("click", scan);
  auto.addEventListener("change", schedule);
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden && auto.checked) scan();
    else schedule();
  });
  scan();
})();
