/** Splits "dir/file.go:1–9" so the directory can be cut short and the file never is. */
export function splitLocation(location: string): { dir: string; file: string } {
  const at = location.lastIndexOf("/") + 1;
  return { dir: location.slice(0, at), file: location.slice(at) };
}
