import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";

/** Renders message bodies with quiet, document-like MD3 styling. */
export function Markdown({ content }: { content: string }) {
  return (
    <div className="min-w-0 break-words text-body-lg leading-relaxed text-on-surface">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        components={{
          a: (props) => <a {...props} target="_blank" rel="noreferrer" className="break-words text-primary hover:underline" />,
          code: ({ className, children, ...props }) => {
            const isBlock = /language-/.test(className ?? "");
            if (isBlock) {
              return (
                <code
                  className="block max-w-full overflow-x-auto rounded-md3-md border border-outline-variant bg-surface-high px-3 py-2 font-mono text-sm text-on-surface"
                  {...props}
                >
                  {children}
                </code>
              );
            }
            return (
              <code className="break-all rounded-[5px] bg-surface-high px-1.5 py-0.5 font-mono text-[0.86em] text-on-surface" {...props}>
                {children}
              </code>
            );
          },
          pre: ({ children }) => <>{children}</>,
          table: ({ children }) => (
            <div className="max-w-full overflow-x-auto">
              <table className="w-full border-collapse text-body-md" {...({} as object)}>
                {children}
              </table>
            </div>
          ),
          th: ({ children }) => (
            <th className="border-b border-outline-variant px-2.5 py-1.5 text-left font-medium text-on-surface-variant">{children}</th>
          ),
          td: ({ children }) => <td className="border-b border-outline-variant px-2.5 py-1.5">{children}</td>,
          blockquote: ({ children }) => (
            <blockquote className="border-l-2 border-primary/50 pl-3 text-on-surface-variant">{children}</blockquote>
          ),
        }}
      >
        {content}
      </ReactMarkdown>
    </div>
  );
}
