import React from "react";
import { BookOpen } from "lucide-react";

export function DocumentationLink({ showLabel = false }) {
  return <a className="documentation-link inline-flex shrink-0 items-center justify-center gap-2 rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring" href="/docs/" target="_blank" rel="noopener noreferrer" title="使用文档（新标签页打开）" aria-label="使用文档（新标签页打开）"><BookOpen size={16} aria-hidden="true" />{showLabel && <span>使用文档</span>}</a>;
}
