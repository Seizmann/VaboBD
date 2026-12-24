import { z } from "zod";
import { BLOCK_TYPES, serializeBlocks, type Block } from "@vabobd/blocks";
import type { Backend } from "./backend.js";

// Tool input schemas derive from packages/blocks (single source of truth).
export const blockSchema = z.looseObject({
  type: z.enum(BLOCK_TYPES),
  animation: z.enum(["none", "fade", "slide", "zoom", "typewriter", "gradient", "bounce", "scroll-reveal"]).optional(),
  align: z.enum(["left", "center", "right"]).optional(),
  theme: z.enum(["none", "cream", "green", "gold", "rose", "sky", "dark"]).optional(),
  radius: z.number().min(0).max(64).optional(),
  shadow: z.number().int().min(0).max(3).optional(),
});

export const createPostInput = z.object({
  title: z.string().min(1).max(300),
  category_slug: z.string().min(1),
  tags: z.array(z.string()).max(10).default([]),
  excerpt: z.string().max(500).optional(),
  slug: z.string().regex(/^[a-z0-9]+(-[a-z0-9]+)*$/).optional(),
  featured_media_id: z.string().min(1),
  blocks: z.array(blockSchema).min(1).max(200),
});

export const MAX_IMAGE_BYTES = 10 * 1024 * 1024;

export function decodeImageBase64(input: string): Uint8Array {
  const clean = input.replace(/^data:[^;]+;base64,/, "").replace(/\s/g, "");
  const bytes = Buffer.from(clean, "base64");
  if (bytes.length === 0) throw new Error("image_base64 is empty or invalid");
  if (bytes.length > MAX_IMAGE_BYTES) throw new Error("Image must be at most 10 MB");
  return new Uint8Array(bytes);
}

export interface ToolResult {
  [key: string]: unknown;
  content: { type: "text"; text: string }[];
  isError?: boolean;
}

function ok(data: unknown): ToolResult {
  return { content: [{ type: "text", text: JSON.stringify(data, null, 2) }] };
}

export function makeHandlers(backend: Backend) {
  const wrap = (fn: () => Promise<unknown>) => async (): Promise<ToolResult> => {
    try {
      return ok(await fn());
    } catch (err) {
      return {
        content: [{ type: "text", text: err instanceof Error ? err.message : String(err) }],
        isError: true,
      };
    }
  };
  return {
    searchPosts: (args: { query: string; limit?: number }) =>
      wrap(() => backend.searchPosts(args.query, args.limit ?? 10))(),
    listPosts: (args: { limit?: number }) =>
      wrap(() => backend.listPosts(args.limit ?? 10))(),
    getPost: (args: { slug: string }) => wrap(() => backend.getPost(args.slug))(),
    listCategories: () => wrap(() => backend.listCategories())(),
    listTags: () => wrap(() => backend.listTags())(),
    getStats: () => wrap(() => backend.stats())(),
    createPost: (args: z.infer<typeof createPostInput>) =>
      wrap(() =>
        backend.publishPost({
          title: args.title,
          slug: args.slug ?? "",
          category_slug: args.category_slug,
          tags: args.tags,
          excerpt: args.excerpt ?? "",
          featured_media_id: args.featured_media_id,
          block_json: serializeBlocks(args.blocks as Block[]),
        }),
      )(),
    uploadImage: (args: { image_base64: string; purpose?: string; alt_text?: string }) =>
      wrap(async () =>
        backend.uploadImage(
          decodeImageBase64(args.image_base64),
          args.purpose ?? "featured",
          args.alt_text ?? "",
        ),
      )(),
  };
}

export const PUBLISH_SKILL = `# Publishing on VaboBD.top

VaboBD is a Bangla community blog. AI posts publish DIRECTLY from the
official account with a small AI label; there is a daily AI post limit
(default 3, Asia/Dhaka day) and an admin emergency switch.

Workflow:
1. search_posts first — never duplicate an existing title/topic.
2. list_categories and pick the closest category_slug; tags must contain
   English letters/digits (max 10).
3. upload_image with purpose "featured" (1200x630 crop applied server-side,
   WebP, metadata stripped) and keep the returned media id. A featured
   image is REQUIRED for AI posts.
4. Write in Bangla script (technical terms may stay English). Use animated
   blocks: heading, paragraph, callout, list, quote, table, timeline,
   accordion, button. Keep animations tasteful (fade/slide/scroll-reveal).
5. create_post publishes immediately. Verify facts before publishing;
   never fabricate news, prices, or quotes. No raw HTML.
`;
