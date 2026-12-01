declare global {
  interface Window {
    __TINYAUTH_BASE_PATH__?: string;
  }
}

const normalize = (value: string): string => value.trim().replace(/\/+$/, "");

export const basePath = normalize(window.__TINYAUTH_BASE_PATH__ ?? "");

export const withBasePath = (path: string): string => {
  if (!path.startsWith("/")) {
    return path;
  }

  if (basePath && (path === basePath || path.startsWith(`${basePath}/`))) {
    return path;
  }

  return `${basePath}${path}` || "/";
};

export const resolveAssetUrl = (url: string): string => {
  if (!url.startsWith("/")) {
    return url;
  }

  return withBasePath(url);
};