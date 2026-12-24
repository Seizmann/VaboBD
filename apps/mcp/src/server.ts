import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { z } from "zod";
import { Backend } from "./backend.js";
import { createPostInput, makeHandlers, PUBLISH_SKILL } from "./tools.js";

const readOnly = { readOnlyHint: true, destructiveHint: false, openWorldHint: true };
const write = { readOnlyHint: false, destructiveHint: false, openWorldHint: true };

export function createMcpServer(backend: Backend): McpServer {
  const h = makeHandlers(backend);
  const server = new McpServer({ name: "vabobd", version: "0.1.0" });

  server.registerTool("search_posts", {
    title: "Search VaboBD posts",
    description: "Search published VaboBD posts (Bangla + Banglish, typo tolerant). Use before creating a post to avoid duplicates.",
    inputSchema: { query: z.string().min(1), limit: z.number().int().min(1).max(50).optional() },
    annotations: readOnly,
  }, (args) => h.searchPosts(args));

  server.registerTool("list_posts", {
    title: "List recent VaboBD posts",
    description: "List most recent published posts.",
    inputSchema: { limit: z.number().int().min(1).max(50).optional() },
    annotations: readOnly,
  }, (args) => h.listPosts(args));

  server.registerTool("get_post", {
    title: "Get a VaboBD post",
    description: "Read one published post by slug, including its block_json.",
    inputSchema: { slug: z.string().min(1) },
    annotations: readOnly,
  }, (args) => h.getPost(args));

  server.registerTool("list_categories", {
    title: "List categories",
    description: "List post categories with slugs. create_post needs a category_slug from here.",
    inputSchema: {},
    annotations: readOnly,
  }, () => h.listCategories());

  server.registerTool("list_tags", {
    title: "List popular tags",
    description: "List popular tags. Tags must contain English letters/digits.",
    inputSchema: {},
    annotations: readOnly,
  }, () => h.listTags());

  server.registerTool("get_stats", {
    title: "VaboBD AI publishing stats",
    description: "Published/AI post counts, total views, AI posts today vs daily limit, emergency switch state.",
    inputSchema: {},
    annotations: readOnly,
  }, () => h.getStats());

  server.registerTool("upload_image", {
    title: "Upload an image",
    description: "Upload a JPEG/PNG/WebP/GIF image (base64, max 10 MB) through the backend pipeline (WebP conversion, metadata stripped). purpose=featured crops to 1200x630. Returns media id + URL; featured_media_id is required by create_post.",
    inputSchema: {
      image_base64: z.string().min(1),
      purpose: z.enum(["featured", "inline", "avatar"]).optional(),
      alt_text: z.string().max(500).optional(),
    },
    annotations: write,
  }, (args) => h.uploadImage(args));

  server.registerTool("create_post", {
    title: "Publish an AI post on VaboBD",
    description: "Publish a post DIRECTLY as the official AI account (small AI label shown). Requires featured_media_id from upload_image. Daily AI limit and duplicate-title checks are enforced by the backend. Blocks are animated block_json (heading, paragraph, callout, list, quote, table, timeline, accordion, button, image, gallery, code, warning, spoiler, divider, tabs). Write in Bangla script.",
    inputSchema: createPostInput.shape,
    annotations: write,
  }, (args) => h.createPost(args));

  server.registerResource("publish-skill", "skill://publish-blog-post", {
    title: "Publish a blog post on VaboBD",
    description: "Workflow and rules for AI publishing on VaboBD.top",
    mimeType: "text/markdown",
  }, async (uri) => ({
    contents: [{ uri: uri.href, mimeType: "text/markdown", text: PUBLISH_SKILL }],
  }));

  return server;
}
