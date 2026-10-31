import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";

/** Renders message bodies with quiet, document-like styling. */
export function Markdown({ content }: { content: string }) {
  return (
    <div className="md-body text-[14px] leading-relaxed text-ink">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        components={{
          a: (props) => <a {...props} target="_blank" rel="noreferrer" className="text-brand hover:underline" />,
          code: ({ className, children, ...props }) => {
            const isBlock = /language-/.test(className ?? "");
            if (isBlock) {
              return (
                <code className="block overflow-x-auto rounded-md border border-line bg-surface-muted px-3 py-2 font-mono text-[12.5px] text-ink" {...props}>
                  {children}
                </code>
              );
            }
            return (
              <code className="rounded-[5px] bg-surface-muted px-1.5 py-0.5 font-mono text-[0.86em] text-ink" {...props}>
                {children}
              </code>
            );
          },
          pre: ({ children }) => <>{children}</>,
          table: ({ children }) => (
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-[13px]" {...({} as object)}>
                {children}
              </table>
            </div>
          ),
          th: ({ children }) => (
            <th className="border-b border-line px-2.5 py-1.5 text-left font-medium text-ink-secondary">{children}</th>
          ),
          td: ({ children }) => <td className="border-b border-line px-2.5 py-1.5">{children}</td>,
          blockquote: ({ children }) => (
            <blockquote className="border-l-2 border-brand-soft-line pl-3 text-ink-secondary">{children}</blockquote>
          ),
        }}
      >
        {content}
      </ReactMarkdown>
    </div>
  );
}
