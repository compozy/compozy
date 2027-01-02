/** On Windows and Linux, the ID holds the program name and a digest: `windows:excel:<sha256>`. */
const EXECUTABLE_ID = /^[a-z]+:([^:]+):[a-f0-9]{64}$/;

/** The name of an app for a person. An app without a name keeps the readable part of its ID. */
export function nativeAppName(app: { app_id: string; display_name?: string | null }): string {
  return app.display_name || EXECUTABLE_ID.exec(app.app_id)?.[1] || app.app_id;
}
