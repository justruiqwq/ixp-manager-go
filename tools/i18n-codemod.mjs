#!/usr/bin/env node
// Codemod: wrap user-visible strings in the SPA with t() so they can be
// translated (see web/src/i18n.tsx). English stays the source language.
//
//   node tools/i18n-codemod.mjs "web/src/pages/**/*.tsx"
//
// Handles: JSX text nodes, JSX attributes (title/placeholder/description/
// label/alt/aria-label), object-literal label/header/description/title
// properties, toast messages and `throw new Error("...")`.
// Requires a TypeScript with the classic JS API on NODE_PATH (typescript@5).
import fs from "node:fs";
import { createRequire } from "node:module";
import { globSync } from "node:fs";

const require = createRequire(import.meta.url);
let ts;
try {
  ts = require("typescript");
  if (!ts.createSourceFile) throw new Error("no api");
} catch {
  ts = require("/tmp/ts/node_modules/typescript");
}

const WRAP_ATTRS = new Set(["title", "placeholder", "description", "label", "alt", "aria-label"]);
const WRAP_PROPS = new Set(["label", "header", "description", "title"]);
const TOAST_METHODS = new Set(["success", "error", "info", "warning", "message", "loading"]);

function unescapeJsx(s) {
  return s.replace(/&amp;/g, "&").replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&nbsp;/g, " ").replace(/&#39;/g, "'");
}
function lit(s) {
  return JSON.stringify(s);
}
function isTranslatable(s) {
  // Needs at least a letter (Latin or CJK); pure punctuation/numbers stay.
  return /[A-Za-z一-鿿]/.test(s);
}

export function transform(source) {
  const sf = ts.createSourceFile("file.tsx", source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const edits = [];
  const add = (start, end, text) => edits.push({ start, end, text });

  function visit(node) {
    if (ts.isJsxText(node)) {
      const raw = node.getFullText(sf).slice(node.getLeadingTriviaWidth(sf)); // text without leading trivia
      const text = unescapeJsx(raw);
      const trimmed = text.trim();
      if (trimmed && isTranslatable(trimmed) && !trimmed.includes("{")) {
        const before = source[node.getStart(sf) - 1];
        const after = source[node.getEnd()];
        // Keep inline spacing: "Files <Badge>" and "<b>X</b> ports".
        const lead = /\S$/.test(source.slice(Math.max(0, node.getStart(sf) - 1), node.getStart(sf))) || before === ">" ? (text.startsWith(" ") ? " " : "") : "";
        const trail = after === "<" && /\s$/.test(text) ? " " : "";
        add(node.getStart(sf), node.getEnd(), `${lead}{t(${lit(trimmed)})}${trail}`);
      }
      return;
    }
    if (ts.isJsxAttribute(node) && node.initializer && ts.isStringLiteral(node.initializer)) {
      const name = node.name.getText(sf);
      const value = node.initializer.text;
      if (WRAP_ATTRS.has(name) && isTranslatable(value)) {
        add(node.initializer.getStart(sf), node.initializer.getEnd(), `{t(${lit(value)})}`);
      }
      return;
    }
    if (ts.isPropertyAssignment(node) && ts.isStringLiteral(node.initializer)) {
      const name = node.name.getText(sf).replace(/^["']|["']$/g, "");
      if (WRAP_PROPS.has(name) && isTranslatable(node.initializer.text)) {
        add(node.initializer.getStart(sf), node.initializer.getEnd(), `t(${lit(node.initializer.text)})`);
      }
    }
    // Ternaries: cond ? "A" : "B" (and nested) anywhere.
    if (ts.isConditionalExpression(node)) {
      for (const branch of [node.whenTrue, node.whenFalse]) {
        if (ts.isStringLiteral(branch) && isTranslatable(branch.text)) add(branch.getStart(sf), branch.getEnd(), `t(${lit(branch.text)})`);
      }
    }
    // Fallbacks: value ?? "Unknown" / value || "Unknown".
    if (ts.isBinaryExpression(node) && (node.operatorToken.kind === ts.SyntaxKind.QuestionQuestionToken || node.operatorToken.kind === ts.SyntaxKind.BarBarToken)) {
      const r = node.right;
      if (ts.isStringLiteral(r) && isTranslatable(r.text) && !ts.isStringLiteral(node.left)) add(r.getStart(sf), r.getEnd(), `t(${lit(r.text)})`);
    }
    if (ts.isCallExpression(node) && node.arguments.length >= 1) {
      const a0 = node.arguments[0];
      if (ts.isStringLiteral(a0) && isTranslatable(a0.text)) {
        const callee = node.expression;
        const isToast = ts.isPropertyAccessExpression(callee) && callee.expression.getText(sf) === "toast" && TOAST_METHODS.has(callee.name.text);
        const isError = ts.isNewExpression(node) && node.expression.getText(sf) === "Error";
        if (isToast) add(a0.getStart(sf), a0.getEnd(), `t(${lit(a0.text)})`);
        // setError("..."), confirm("..."), alert("...") etc.
        const name = ts.isIdentifier(callee) ? callee.text : ts.isPropertyAccessExpression(callee) ? callee.name.text : "";
        if (/^(set(Error|Message|Msg|Info|Notice|Summary|Warning|Status|Result)s?)$|^(confirm|alert|validate)$/.test(name)) {
          add(a0.getStart(sf), a0.getEnd(), `t(${lit(a0.text)})`);
        }
      }
      return ts.forEachChild(node, visit);
    }
    if (ts.isNewExpression(node) && node.expression.getText(sf) === "Error" && node.arguments && node.arguments[0] && ts.isStringLiteral(node.arguments[0])) {
      const a0 = node.arguments[0];
      if (isTranslatable(a0.text)) add(a0.getStart(sf), a0.getEnd(), `t(${lit(a0.text)})`);
    }
    ts.forEachChild(node, visit);
  }
  visit(sf);
  if (!edits.length) return { out: source, count: 0 };
  edits.sort((a, b) => b.start - a.start);
  let out = source;
  for (const e of edits) out = out.slice(0, e.start) + e.text + out.slice(e.end);
  // Add the import after the last import statement.
  if (!/from\s+"@\/i18n"/.test(out)) {
    const sf2 = ts.createSourceFile("file.tsx", out, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
    let lastImportEnd = 0;
    sf2.forEachChild((n) => {
      if (ts.isImportDeclaration(n)) lastImportEnd = n.getEnd();
    });
    out = out.slice(0, lastImportEnd) + '\nimport { t } from "@/i18n";' + out.slice(lastImportEnd);
  }
  return { out, count: edits.length };
}

if (process.argv[1] === new URL(import.meta.url).pathname) {
  const patterns = process.argv.slice(2);
  let files = [];
  for (const p of patterns) files.push(...globSync(p));
  let total = 0;
  for (const f of files) {
    const src = fs.readFileSync(f, "utf8");
    const { out, count } = transform(src);
    if (count) {
      fs.writeFileSync(f, out);
      total += count;
      console.log(`${f}: ${count}`);
    }
  }
  console.log("total", total);
}
