"use client";

import dynamic from "next/dynamic";
import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import type { OnMount, OnValidate } from "@monaco-editor/react";
import {
  MAX_FUNCTION_SOURCE_BYTES,
  extractFunctionMethod,
  preflightSourceChecks,
  sourceByteLength,
  studioSnippets,
} from "../lib/function-studio";

const MonacoEditor = dynamic(() => import("@monaco-editor/react"), { ssr: false, loading: () => <p role="status" className="editor-loading">Loading source editor…</p> });
type MonacoInstance = Parameters<OnMount>[0];
type EditorTheme = "vs" | "vs-dark";

function cursorPositionForOffset(text: string, offset: number): { lineNumber: number; column: number } {
  const before = text.slice(0, Math.max(0, offset));
  const lines = before.split("\n");
  return { lineNumber: lines.length, column: (lines[lines.length - 1]?.length ?? 0) + 1 };
}

export function FunctionEditor({
  source, onChange, onValidate, validating = false, validationMessage = "", validationOK = false,
  readOnly = false, expanded = false, onSave, saveEnabled = false, initialTheme = "vs",
}: {
  source: string;
  onChange: (source: string) => void;
  onValidate?: () => void;
  validating?: boolean;
  validationMessage?: string;
  validationOK?: boolean;
  readOnly?: boolean;
  expanded?: boolean;
  onSave?: () => void;
  saveEnabled?: boolean;
  initialTheme?: EditorTheme;
}) {
  const [diagnostics, setDiagnostics] = useState<{ line: number; column: number; message: string }[]>([]);
  const [theme, setTheme] = useState<EditorTheme>(initialTheme);
  const [wrap, setWrap] = useState(false);
  const [plainMode, setPlainMode] = useState(false);
  const [snippetsOpen, setSnippetsOpen] = useState(false);
  const [ready, setReady] = useState(false);
  const [position, setPosition] = useState({ lineNumber: 1, column: 1 });
  const [toolMessage, setToolMessage] = useState("");
  const editorRef = useRef<MonacoInstance | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const saveRef = useRef({ onSave, saveEnabled, readOnly });
  const cursorSubscription = useRef<{ dispose: () => void } | null>(null);

  useEffect(() => { saveRef.current = { onSave, saveEnabled, readOnly }; }, [onSave, saveEnabled, readOnly]);
  useEffect(() => () => { cursorSubscription.current?.dispose(); editorRef.current = null; }, []);

  const showDiagnostics: OnValidate = markers => setDiagnostics(markers.filter(marker => marker.severity === 8).map(marker => ({ line: marker.startLineNumber, column: marker.startColumn, message: marker.message })));
  const mountEditor: OnMount = (editor, monaco) => {
    editorRef.current = editor;
    setReady(true);
    cursorSubscription.current?.dispose();
    cursorSubscription.current = editor.onDidChangeCursorPosition(event => setPosition(event.position));
    if (onSave) editor.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyS, () => {
      const current = saveRef.current;
      if (current.saveEnabled && !current.readOnly) current.onSave?.();
    });
  };

  async function editorAction(action: "actions.find" | "editor.action.formatDocument") {
    const editor = editorRef.current;
    const command = editor?.getAction(action);
    setToolMessage("");
    if (!editor || !command || !command.isSupported()) {
      setToolMessage("This editor action is not available.");
      return;
    }
    try { editor.focus(); await command.run(); }
    catch { setToolMessage("Could not complete the editor action."); }
  }

  function insertSnippet(code: string) {
    if (readOnly) return;
    setToolMessage("");
    if (!plainMode && editorRef.current) {
      const editor = editorRef.current;
      const selection = editor.getSelection();
      if (selection) {
        editor.executeEdits("studio-snippet", [{ range: selection, text: code, forceMoveMarkers: true }]);
        editor.focus();
        setToolMessage("Snippet inserted at cursor.");
        return;
      }
    }
    if (plainMode && textareaRef.current) {
      const el = textareaRef.current;
      const start = el.selectionStart ?? source.length;
      const end = el.selectionEnd ?? source.length;
      const next = source.slice(0, start) + code + source.slice(end);
      onChange(next);
      setToolMessage("Snippet inserted at cursor.");
      return;
    }
    // Insert cleanly before the final closing brace when possible.
    const closing = source.lastIndexOf("}");
    const next = closing > 0 ? source.slice(0, closing) + code + source.slice(closing) : source + "\n" + code;
    onChange(next);
    setToolMessage("Snippet inserted into handler.");
  }

  function handlePlainKeyDown(event: KeyboardEvent<HTMLTextAreaElement>) {
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "s") {
      event.preventDefault();
      if (saveEnabled && !readOnly) onSave?.();
      return;
    }
    if (event.key === "Tab" && !readOnly) {
      event.preventDefault();
      const el = event.currentTarget;
      const start = el.selectionStart;
      const end = el.selectionEnd;
      const next = source.slice(0, start) + "  " + source.slice(end);
      onChange(next);
      requestAnimationFrame(() => {
        el.selectionStart = el.selectionEnd = start + 2;
      });
    }
  }

  const sourceBytes = sourceByteLength(source);
  const detectedMethod = extractFunctionMethod(source);
  const preflightChecks = preflightSourceChecks(source);
  const allPreflightOK = preflightChecks.every(check => check.ok);

  return <section className={"monaco-function-editor function-code-editor" + (theme === "vs-dark" ? " is-dark" : "")} aria-label="Function source code editor">
    <div className="monaco-editor-actions">
      <span className="function-code-language">
        JavaScript <small>· {plainMode ? "Plain text" : "Monaco"}</small>
        {" "}
        <code className={"studio-method-badge" + (detectedMethod ? "" : " is-missing")}>{detectedMethod ?? "Method missing"}</code>
      </span>
      <div className="function-code-tools" role="group" aria-label="Editor tools">
        {!plainMode && <button type="button" disabled={!ready} onClick={() => void editorAction("actions.find")}>Find</button>}
        {!plainMode && <button type="button" disabled={!ready || readOnly} onClick={() => void editorAction("editor.action.formatDocument")}>Format</button>}
        <button type="button" aria-pressed={wrap} onClick={() => setWrap(value => !value)}>Word wrap</button>
        <button type="button" aria-label="Dark editor theme" aria-pressed={theme === "vs-dark"} onClick={() => setTheme(value => value === "vs" ? "vs-dark" : "vs")}>Dark theme</button>
        <button type="button" aria-pressed={plainMode} onClick={() => { setPlainMode(value => !value); setToolMessage(""); }}>{plainMode ? "Monaco editor" : "Plain editor"}</button>
        <button type="button" aria-expanded={snippetsOpen} onClick={() => setSnippetsOpen(value => !value)}>Snippets</button>
        {onValidate && <button type="button" disabled={validating || readOnly} onClick={onValidate}>{validating ? "Checking…" : "Check syntax"}</button>}
      </div>
    </div>
    {snippetsOpen && <div className="studio-snippets-drawer" role="region" aria-label="Context API snippets">
      <div className="studio-snippets-header">
        <strong>Sandbox Context API &amp; Snippets</strong>
        <span className="muted">Available on <code>handler(input, context)</code>: <code>context.project</code>, <code>context.auth</code>, <code>context.execution</code>, <code>context.helpers.call</code>, <code>context.plugins.call</code></span>
      </div>
      <div className="studio-snippets-grid">
        {studioSnippets.map(snippet => (
          <article key={snippet.id} className="studio-snippet-card">
            <div>
              <strong>{snippet.title}</strong>
              <p className="muted">{snippet.description}</p>
            </div>
            <button type="button" className="secondary" disabled={readOnly} onClick={() => insertSnippet(snippet.code)}>Insert</button>
          </article>
        ))}
      </div>
    </div>}
    {plainMode ? (
      <textarea
        ref={textareaRef}
        aria-label="Function JavaScript source"
        className={"studio-plain-editor" + (theme === "vs-dark" ? " is-dark" : "") + (wrap ? " is-wrap" : "")}
        style={{ minHeight: expanded ? "clamp(520px, 76dvh, 1200px)" : "clamp(400px, 58dvh, 900px)" }}
        value={source}
        readOnly={readOnly}
        spellCheck={false}
        onKeyDown={handlePlainKeyDown}
        onSelect={event => setPosition(cursorPositionForOffset(event.currentTarget.value, event.currentTarget.selectionStart ?? 0))}
        onChange={event => {
          setDiagnostics([]);
          setPosition(cursorPositionForOffset(event.target.value, event.target.selectionStart ?? 0));
          onChange(event.target.value);
        }}
      />
    ) : (
      <MonacoEditor
        height={expanded ? "clamp(520px, 76dvh, 1200px)" : "clamp(400px, 58dvh, 900px)"}
        language="javascript"
        theme={theme}
        value={source}
        onMount={mountEditor}
        onChange={value => { setDiagnostics([]); onChange(value ?? ""); }}
        onValidate={showDiagnostics}
        loading={<p role="status" className="editor-loading">Loading Monaco…</p>}
        options={{
          ariaLabel: "Function JavaScript source",
          automaticLayout: true,
          readOnly,
          minimap: { enabled: false },
          lineNumbers: "on",
          folding: true,
          wordWrap: wrap ? "on" : "off",
          tabSize: 2,
          insertSpaces: true,
          scrollBeyondLastLine: false,
          fontSize: 13,
          lineHeight: 21,
          suggestOnTriggerCharacters: true,
          quickSuggestions: true,
        }}
      />
    )}
    <div className="function-code-status">
      <span>{plainMode || ready ? "Ln " + position.lineNumber + ", Col " + position.column : "Editor loading"}</span>
      <span>{source.split("\n").length} lines</span>
      <span>{sourceBytes.toLocaleString()} / {MAX_FUNCTION_SOURCE_BYTES.toLocaleString()} B</span>
      <span>{allPreflightOK ? "Contract checks OK" : "Contract warnings"}</span>
      <span>{diagnostics.length ? diagnostics.length + " editor errors" : "No editor errors reported"}</span>
      {onSave && <span className="function-code-shortcut">Ctrl/⌘ + S to save</span>}
    </div>
    <div className="studio-preflight-strip" aria-label="Client source contract checks">
      {preflightChecks.map(check => (
        <span key={check.id} className={"studio-preflight-pill " + (check.ok ? "is-ok" : "is-warn")} title={check.detail}>
          {check.ok ? "✓" : "!"} {check.label}: {check.detail}
        </span>
      ))}
    </div>
    {toolMessage && <p className="function-code-note" role="status">{toolMessage}</p>}
    {!!diagnostics.length && <details className="editor-diagnostic"><summary>{diagnostics.length} editor diagnostics</summary><ul>{diagnostics.slice(0, 20).map((item, index) => <li key={index}><button type="button" className="secondary" disabled={!ready || plainMode} onClick={() => { editorRef.current?.setPosition({ lineNumber: item.line, column: item.column }); editorRef.current?.revealLineInCenter(item.line); editorRef.current?.focus(); }}>Line {item.line}:{item.column}</button> {item.message}</li>)}</ul></details>}
    {validationMessage && <div className={"editor-diagnostic " + (validationOK ? "valid" : "invalid")} role={validationOK ? "status" : "alert"}><strong>{validationOK ? "Host preflight passed" : "Host preflight failed"}</strong><span>{validationMessage}</span></div>}
    <p className="function-code-note">Editor diagnostics and client checks are advisory. Host preflight checks the source contract; sandbox execution is a separate test. JavaScript-compatible modules only.</p>
  </section>;
}
