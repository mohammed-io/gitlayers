// A reviewer can replace github.com with the local host without editing
// the path, PR number or filters. Only route data goes into browser history.
export function githubRoute(pathname: string, search: string) {
  if (!/^\/[a-z0-9][a-z0-9-]*\/[\w.-]+\/(?:pulls|stacks(?:\/[\w.-]+)?|pull\/[1-9]\d*(?:\/(?:commits|files|checks))?)\/?$/i.test(pathname))
    return null;
  const remote = new URL(`https://github.com${pathname}`);
  const params = new URLSearchParams(search);
  for (const key of ["q","page","state","sort","direction","base","head"]) {
    const value = params.get(key);
    if (value) remote.searchParams.set(key,value);
  }
  return `#/gh${remote.pathname}${remote.search}`;
}
