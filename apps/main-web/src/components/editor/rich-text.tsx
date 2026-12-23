"use client";

// Tiptap rich-text field for text-bearing blocks. Storage is NOT the
// ProseMirror doc: onUpdate converts to RichSegments + plain text
// (packages/blocks shape), so renderer/MCP/backend stay schema-simple.
import { useEffect } from "react";
import { EditorContent, useEditor } from "@tiptap/react";
import StarterKit from "@tiptap/starter-kit";
import Placeholder from "@tiptap/extension-placeholder";
import type { RichSegment } from "@vabobd/blocks";
import { docToSegments, segmentsToHtml } from "@/lib/editor";

export function RichTextField({
  rich,
  text,
  placeholder,
  className,
  onChange,
}: {
  rich?: RichSegment[];
  text: string;
  placeholder: string;
  className?: string;
  onChange: (value: { rich: RichSegment[]; text: string }) => void;
}) {
  const editor = useEditor({
    extensions: [
      StarterKit.configure({
        heading: false,
        bulletList: false,
        orderedList: false,
        listItem: false,
        blockquote: false,
        codeBlock: false,
        horizontalRule: false,
        link: { openOnClick: false },
      }),
      Placeholder.configure({ placeholder }),
    ],
    content: segmentsToHtml(rich, text),
    immediatelyRender: false,
    onUpdate: ({ editor: ed }) => onChange(docToSegments(ed.getJSON())),
  });

  // External resets (draft load / duplicate) replace content when the
  // field is not focused, without fighting the author's typing.
  useEffect(() => {
    if (!editor || editor.isFocused) return;
    const current = docToSegments(editor.getJSON()).text;
    if (current !== text) {
      editor.commands.setContent(segmentsToHtml(rich, text), { emitUpdate: false });
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [editor, text]);

  if (!editor) return <div className={`rich-field ${className ?? ""}`} aria-hidden="true" />;

  const btn = (label: string, title: string, active: boolean, run: () => void) => (
    <button
      type="button"
      title={title}
      aria-label={title}
      aria-pressed={active}
      className={active ? "rich-tool active" : "rich-tool"}
      onMouseDown={(e) => e.preventDefault()}
      onClick={run}
    >
      {label}
    </button>
  );

  return (
    <div className={`rich-field ${className ?? ""}`}>
      <div className="rich-toolbar" role="toolbar" aria-label="লেখা সাজানো">
        {btn("B", "Bold", editor.isActive("bold"), () => editor.chain().focus().toggleBold().run())}
        {btn("I", "Italic", editor.isActive("italic"), () => editor.chain().focus().toggleItalic().run())}
        {btn("S", "Strikethrough", editor.isActive("strike"), () => editor.chain().focus().toggleStrike().run())}
        {btn("</>", "Inline code", editor.isActive("code"), () => editor.chain().focus().toggleCode().run())}
        {btn("🔗", "Link", editor.isActive("link"), () => {
          const url = window.prompt("Link-এর ঠিকানা (https://…)");
          if (url) editor.chain().focus().setLink({ href: url }).run();
          else editor.chain().focus().unsetLink().run();
        })}
      </div>
      <EditorContent editor={editor} />
    </div>
  );
}
