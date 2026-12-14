function refKey(ref) {
  return JSON.stringify([ref.address, ref.id]);
}

const ringSize = 1n << 160n;

function hasID(ref) {
  return ref?.address && /^[0-9a-f]{1,40}$/i.test(ref.id);
}

function ringPoint(id, radius) {
  // Measure the upper half back from zero to preserve both sides of the wrap.
  const right = id < ringSize / 2n;
  const turns = Number(right ? id : id - ringSize) / Number(ringSize);
  const phase = turns * 2 * Math.PI;
  return { right, angle: phase - Math.PI / 2, x: radius * Math.sin(phase), y: -radius * Math.cos(phase) };
}

// Compare all responding IDs independently of routing pointers and file holders.
// Distance zero means the key lands exactly on a node, which owns that key.
function clockwiseFrom(hash, nodes) {
  const id = BigInt("0x" + hash);
  const next = [];
  let distance = ringSize;
  for (const { self } of nodes) {
    if (!hasID(self)) continue;
    const gap = (BigInt("0x" + self.id) - id + ringSize) % ringSize;
    if (gap < distance) {
      distance = gap;
      next.length = 0;
    }
    if (gap === distance) next.push(self);
  }
  return { id, next, distance };
}

function graphBadge(diagnosis, ringCount) {
  if (!diagnosis) return null;
  switch (diagnosis.kind) {
    case "singleton":
    case "tail":
    case "missing":
      return {
        text: diagnosis.kind === "singleton" && ringCount > 1 ? `Orphan · Ring ${diagnosis.ring}` : "Orphan",
        color: "#994421",
      };
    case "unresolved":
      return { text: "Unresolved", color: "#815f19" };
    case "ring":
      if (ringCount > 1) {
        const colors = ["#29647d", "#77518a", "#31694b", "#895f22"];
        return { text: `Ring ${diagnosis.ring}`, color: colors[(diagnosis.ring - 1) % colors.length] };
      }
  }
  return null;
}

function renderGraph(svg, nodes, enabledKinds, selectedKey, onSelect, ringCount, trace, addressLabel = ref => ref.address) {
  const focusedKey = svg.ownerDocument.activeElement?.dataset.key;
  svg.replaceChildren();
  svg.style.minWidth = "";
  svg.style.minHeight = "";
  if (!nodes.length) return;

  function draw(parent, tag, attrs = {}, text = "") {
    const el = document.createElementNS("http://www.w3.org/2000/svg", tag);
    for (const [name, value] of Object.entries(attrs)) el.setAttribute(name, value);
    if (text) el.textContent = text;
    parent.append(el);
    return el;
  }

  const styles = {
    successor:   { color: "var(--successor, #176d62)",   label: "Successor" },
    backup:      { color: "var(--backup, #996124)",      label: "Backup successor", dash: "6 3" },
    predecessor: { color: "var(--predecessor, #3871aa)", label: "Predecessor" },
    finger:      { color: "var(--finger, #8659a0)",      label: "Finger", dash: "2 4" },
  };
  nodes = nodes.filter(node => hasID(node.self));
  const observed = new Map(nodes.map(node => [refKey(node.self), node]));
  const refs = new Map(nodes.map(node => [refKey(node.self), node.self]));
  const links = new Map();
  for (const node of nodes) {
    const from = refKey(node.self);
    const targets = new Map();
    links.set(from, targets);
    function link(kind, ref) {
      if (!hasID(ref)) return;
      const to = refKey(ref);
      if (!enabledKinds.has(kind)) {
        if (to === selectedKey) refs.set(to, ref);
        return;
      }
      refs.set(to, ref);
      if (!targets.has(to)) targets.set(to, new Set());
      targets.get(to).add(kind);
    }
    (node.successors || []).forEach((ref, i) => link(i === 0 ? "successor" : "backup", ref));
    link("predecessor", node.predecessor);
    (node.fingers || []).forEach((ref, i) => { if (i > 0) link("finger", ref); });
  }

  const radius = Math.max(128, refs.size * 12);
  const labelRadius = radius + 16;
  const positions = new Map();
  let maxLabelWidth = 45;
  for (const [key, ref] of refs) {
    const id = BigInt("0x" + ref.id);
    const point = ringPoint(id, radius);
    const port = ref.address.split(":").pop();
    const badge = graphBadge(observed.get(key)?.diagnosis, ringCount);
    const label = badge ? `${port} · ${badge.text}` : port;
    const labelWidth = Math.max(45, Math.ceil(label.length * 7.3) + 10);
    maxLabelWidth = Math.max(maxLabelWidth, labelWidth);
    positions.set(key, {
      key, ref, id, ...point, badge, label, labelWidth,
      labelY: point.y * labelRadius / radius,
    });
  }
  // Port labels may move to avoid each other. Their dots and routing edges stay on the ring.
  for (const right of [false, true]) {
    const side = [...positions.values()].filter(p => p.right === right);
    side.sort((a, b) => a.labelY - b.labelY || a.ref.address.localeCompare(b.ref.address));
    let nextY = -labelRadius;
    for (const p of side) {
      p.labelY = Math.max(p.labelY, nextY);
      nextY = p.labelY + 24;
    }
    let lastY = labelRadius;
    for (const p of side.reverse()) {
      p.labelY = Math.min(p.labelY, lastY);
      lastY = p.labelY - 24;
      const rimX = Math.sqrt(Math.max(0, labelRadius ** 2 - p.labelY ** 2));
      p.labelX = (right ? 1 : -1) * (Math.max(Math.abs(p.x), rimX) + 10);
    }
  }
  const extent = radius + 76;
  const halfWidth = extent + maxLabelWidth - 45;
  svg.setAttribute("viewBox", [-halfWidth, -extent, 2 * halfWidth, 2 * extent].join(" "));
  if (refs.size > 12) {
    svg.style.minWidth = `${2 * halfWidth}px`;
    svg.style.minHeight = `${2 * extent}px`;
  }
  const markerDefs = draw(svg, "defs");
  for (const [kind, { color }] of Object.entries(styles)) {
    const marker = draw(markerDefs, "marker", {
      id: "arrow-" + kind, orient: "auto", markerUnits: "userSpaceOnUse",
      markerWidth: 9, markerHeight: 8, refX: 9, refY: 4, viewBox: "0 0 9 8",
    });
    draw(marker, "path", { d: "M0 0 L9 4 L0 8 L2 4 Z", fill: color });
  }
  draw(svg, "circle", { class: "ring-guide", cx: 0, cy: 0, r: radius });
  const ticks = [[0, -1, "0"], [1, 0, "2¹⁵⁸"], [0, 1, "2¹⁵⁹"], [-1, 0, "3×2¹⁵⁸"]];
  for (const [x, y, label] of ticks) {
    draw(svg, "line", { class: "ring-tick", x1: x*(radius-4), y1: y*(radius-4), x2: x*(radius+4), y2: y*(radius+4) });
    draw(svg, "text", {
      class: "ring-scale", x: x*(radius-12), y: y*(radius-15), dy: ".34em",
      "text-anchor": x > 0 ? "end" : x < 0 ? "start" : "middle",
    }, label);
  }
  for (const { x, y, labelX, labelY } of positions.values()) {
    draw(svg, "line", { class: "node-leader", x1: x, y1: y, x2: labelX, y2: labelY });
  }

  const nodeRadius = 6;
  const clearance = nodeRadius + 3;
  function route(from, to, lane, laneCount) {
    const dx = to.x - from.x;
    const dy = to.y - from.y;
    const distance = Math.hypot(dx, dy);
    if (distance < 3 * clearance) {
      // Nearby IDs can share a pixel. Use a short loop even for distinct endpoints.
      const direction = from === to ? 0 : from.key < to.key ? -0.85 : 0.85;
      const angle = from.angle + Math.PI + direction + (lane - (laneCount - 1) / 2) * 0.55;
      function point(node, length, offset) {
        return [node.x + length * Math.cos(angle + offset), node.y + length * Math.sin(angle + offset)];
      }
      return `M${point(from, clearance, -0.7)} C${point(from, 48, -0.55)} ${point(to, 48, 0.55)} ${point(to, clearance, 0.7)}`;
    }
    const bend = Math.min(0.23 * distance, 43) + lane * 23;
    // Reversing the direction reverses the normal, separating reciprocal pointers.
    const cx = (from.x + to.x) / 2 + dy / distance * bend;
    const cy = (from.y + to.y) / 2 - dx / distance * bend;
    function endpoint(node) {
      const scale = clearance / Math.hypot(cx - node.x, cy - node.y);
      return [node.x + (cx - node.x) * scale, node.y + (cy - node.y) * scale];
    }
    return `M${endpoint(from)} Q${cx},${cy} ${endpoint(to)}`;
  }
  for (const [from, targets] of links) {
    for (const [to, kinds] of targets) {
      Array.from(kinds).forEach((kind, lane) => {
        const { color, label, dash } = styles[kind];
        const path = draw(svg, "path", {
          d: route(positions.get(from), positions.get(to), lane, kinds.size), fill: "none",
          stroke: color, "stroke-width": kind === "successor" ? 2.4 : 1.8,
          "stroke-dasharray": dash || "none", "marker-end": `url(#arrow-${kind})`,
          opacity: selectedKey && from !== selectedKey && to !== selectedKey ? 0.33 : 1,
        });
        draw(path, "title", {}, `${refs.get(from).address} → ${refs.get(to).address} (${label})`);
      });
    }
  }
  if (trace && trace.next.length) {
    const key = ringPoint(trace.id, radius);
    const sweep = Number(trace.distance) / Number(ringSize) * 2 * Math.PI;
    const showArrow = sweep * radius > 30;
    if (trace.distance > 0n) {
      // Stop short of the target dot so the arrowhead stays visible.
      const arc = showArrow ? sweep - 12 / radius : sweep;
      const end = key.angle + arc;
      const x = radius * Math.cos(end);
      const y = radius * Math.sin(end);
      draw(svg, "path", {
        class: "key-arc", d: `M${key.x} ${key.y} A${radius} ${radius} 0 ${arc > Math.PI ? 1 : 0} 1 ${x} ${y}`,
        "stroke-dasharray": trace.uncertain ? "6 4" : "none",
      });
      if (showArrow) {
        draw(svg, "path", {
          class: "key-arrow", d: "M3 0 L-7 -5 L-7 5 Z",
          transform: `translate(${x} ${y}) rotate(${end * 180 / Math.PI + 90})`,
        });
      }
    }
    const target = positions.get(refKey(trace.next[0]));
    draw(svg, "circle", { class: "key-target", cx: target.x, cy: target.y, r: 10 });
  }
  // Keep keyboard traversal in clockwise ID order, including IDs sharing a pixel.
  const ordered = [...positions.values()].sort((a, b) =>
    a.id < b.id ? -1 : a.id > b.id ? 1 : a.ref.address.localeCompare(b.ref.address));
  for (const { key, ref, x, y, labelX, labelY, right, badge, label, labelWidth } of ordered) {
    const selected = key === selectedKey;
    const live = observed.has(key);
    const isNext = trace?.next.some(next => refKey(next) === key);
    const accent = isNext ? "var(--file-key)" : badge?.color ?? (live ? "#4c7c6f" : "#9c8760");
    const title = `${addressLabel(ref)} · ${ref.id} · ${badge?.text ?? (live ? "Responded" : "Referenced only")}`;
    const group = draw(svg, "g", {
      transform: `translate(${x} ${y})`, "data-key": key, role: "button", tabindex: 0,
      "aria-label": title, "aria-pressed": selected, cursor: "pointer",
    });
    draw(group, "title", {}, title);
    if (selected) draw(group, "circle", { r: nodeRadius + 4, fill: "none", stroke: "#6d9d90", "stroke-width": 1.3 });
    draw(group, "circle", {
      class: "node-marker", r: nodeRadius, fill: live ? accent : "#fcfaf4",
      stroke: live ? "#234c43" : "#9c8760", "stroke-width": 1.5, "stroke-dasharray": live ? "none" : "3 2",
    });
    const left = labelX - x - (right ? 0 : labelWidth);
    draw(group, "rect", {
      x: left, y: labelY - y - 10, width: labelWidth, height: 20, rx: 5,
      fill: selected ? accent : isNext ? "#fff0de" : badge ? "#fff" : live ? "#edf5f0" : "#fcfaf4",
      stroke: accent, "stroke-dasharray": live ? "none" : "4 3",
    });
    draw(group, "text", {
      x: left + labelWidth / 2, y: labelY - y, "text-anchor": "middle", dy: ".34em", "font-size": 12, "font-weight": 600,
      "font-family": "ui-monospace, monospace", fill: selected ? "white" : "#263e38",
    }, label);
    group.addEventListener("click", () => onSelect(key));
    group.addEventListener("keydown", event => {
      if (event.key === "Enter" || event.key === " ") {
        event.preventDefault();
        onSelect(key);
      }
    });
    if (key === focusedKey) group.focus({ preventScroll: true });
  }
  if (trace) {
    const key = ringPoint(trace.id, radius);
    // Keep an overlapping node visible and clickable through the diamond.
    const overlaps = ordered.some(p => Math.hypot(p.x - key.x, p.y - key.y) < 14);
    draw(svg, "path", {
      class: "file-key-marker", transform: `translate(${key.x} ${key.y})`,
      d: overlaps ? "M0 -14 L14 0 L0 14 L-14 0 Z" : "M0 -7 L7 0 L0 7 L-7 0 Z",
      fill: overlaps ? "none" : "var(--file-key)", stroke: overlaps ? "var(--file-key)" : "white",
    });
  }
}
