// Turns GitHub-style alerts (`> [!NOTE]`) into styled callouts without a dependency.
type Node = {
  type: string;
  value?: string;
  children?: Node[];
  data?: { hName?: string; hProperties?: Record<string, unknown> };
};

const KINDS = ["note", "tip", "important", "warning", "caution"] as const;

function walk(node: Node) {
  if (node.type === "blockquote" && node.children?.length) {
    const first = node.children[0];
    const text = first.type === "paragraph" ? first.children?.[0] : undefined;
    const m = text?.type === "text" ? text.value?.match(/^\[!(\w+)\][ \t]*\n?/) : null;
    if (m && text && (KINDS as readonly string[]).includes(m[1].toLowerCase())) {
      const kind = m[1].toLowerCase();
      text.value = (text.value ?? "").slice(m[0].length);
      if (!text.value && first.children) first.children.shift();
      if (!first.children?.length) node.children.shift();
      node.data = {
        hName: "aside",
        hProperties: { className: ["callout", `callout-${kind}`], "data-kind": kind },
      };
    }
  }
  node.children?.forEach(walk);
}

export function remarkCallouts() {
  return (tree: Node) => walk(tree);
}
