import { notFound } from "next/navigation";

// Route unknown paths through the localized shell and its not-found boundary.
export default function MissingPage() {
  notFound();
}
