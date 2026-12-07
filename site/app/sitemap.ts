import type { MetadataRoute } from "next";
import { getDocs } from "@/lib/docs";
import { SITE_URL, UPDATED } from "@/lib/site";

export default function sitemap(): MetadataRoute.Sitemap {
  const lastModified = new Date(UPDATED);

  return [
    { url: SITE_URL, lastModified, changeFrequency: "weekly", priority: 1 },
    { url: `${SITE_URL}/docs`, lastModified, changeFrequency: "weekly", priority: 0.8 },
    ...getDocs().map((doc) => ({
      url: `${SITE_URL}/docs/${doc.slug}`,
      lastModified,
      changeFrequency: "monthly" as const,
      priority: 0.6,
    })),
  ];
}
