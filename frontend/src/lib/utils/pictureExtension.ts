/** A rectangle in CSS pixels. */
export type Box = { x: number; y: number; width: number; height: number };

/** The picture that the viewer shows right now. */
export type ShownPicture = {
  source: HTMLImageElement | HTMLCanvasElement;
  /** Changes whenever the source has other pixels than before. */
  revision: number;
  /** Where the whole picture is, after turning and zooming, in the coordinates of the window. */
  box: Box;
  /** The part of the window that it can be seen in. */
  clip: Box;
  /** Quarter turns, clockwise. */
  turns: number;
};

/** Continues the picture beyond its edges, or puts a stretched, blurred copy of it behind. */
export type ContinuingLook = 'extend' | 'blur';

export type ExtensionScene = {
  /** Where the canvas is, in the coordinates of the window. */
  canvas: Box;
  /** What the picture fades into with the distance, as RGB from 0 to 1. */
  fadeTo: [number, number, number];
  look: ContinuingLook;
};

export type PictureExtension = {
  /** Draws around the picture. Returns false if it has no pixels yet. */
  draw: (picture: ShownPicture, scene: ExtensionScene) => boolean;
  dispose: () => void;
};

const vertexShader = `#version 300 es
void main() {
  gl_Position = vec4(gl_VertexID == 1 ? 3.0 : -1.0, gl_VertexID == 2 ? 3.0 : -1.0, 0.0, 1.0);
}`;

const fragmentShader = `#version 300 es
precision highp float;
uniform sampler2D picture;
uniform vec4 box;
uniform vec4 behind;
uniform bool copy;
uniform vec4 seen;
uniform vec4 detail;
uniform int turns;
uniform vec2 size;
uniform vec2 pixels;
uniform vec3 fadeTo;
out vec4 color;

// How much of the picture gives way to that color far away.
const float fade = 0.55;
// How far the copy is blurred, as a part of its size.
const float copyBlur = 0.035;
// How much of each half of the copy shows next to the picture.
const float copyShown = 0.35;

// Smooth where the usual filtering of an enlarged texture shows its pixels.
vec3 cubic(vec2 uv, float level) {
  vec2 texels = vec2(textureSize(picture, int(level)));
  vec2 at = uv * texels - 0.5;
  vec2 f = fract(at);
  at -= f;
  vec2 f2 = f * f;
  vec2 f3 = f2 * f;
  vec2 w0 = (1.0 - f) * (1.0 - f) * (1.0 - f) / 6.0;
  vec2 w1 = (4.0 - 6.0 * f2 + 3.0 * f3) / 6.0;
  vec2 w3 = f3 / 6.0;
  vec2 w2 = 1.0 - w0 - w1 - w3;
  vec2 g0 = w0 + w1;
  vec2 g1 = w2 + w3;
  vec2 a = (at - 0.5 + w1 / g0) / texels;
  vec2 b = (at + 1.5 + w3 / g1) / texels;
  return g0.y * (g0.x * textureLod(picture, a, level).rgb + g1.x * textureLod(picture, vec2(b.x, a.y), level).rgb)
       + g1.y * (g0.x * textureLod(picture, vec2(a.x, b.y), level).rgb + g1.x * textureLod(picture, b, level).rgb);
}

float outside(vec2 at) {
  return length(max(max(seen.xy - at, at - seen.zw), 0.0));
}

// Mirrors what is outside of 0 to 1, but never reaches further in than this part.
// Not at all where the edge is a border or a plain background, which just goes on.
vec2 mirrored(vec2 uv) {
  vec2 over = max(max(-uv, uv - 1.0), 0.0);
  vec2 reach = 0.001 + 0.1 * mix(detail.xy, detail.zw, step(0.5, uv));
  vec2 depth = reach * (1.0 - exp(-over / reach));
  return mix(mix(uv, depth, lessThan(uv, vec2(0.0))), 1.0 - depth, greaterThan(uv, vec2(1.0)));
}

// From the screen to the pixels, which are not turned.
vec2 turned(vec2 uv) {
  if (turns == 1) return vec2(uv.y, 1.0 - uv.x);
  if (turns == 2) return 1.0 - uv;
  if (turns == 3) return vec2(1.0 - uv.y, uv.x);
  return uv;
}

vec2 position(vec2 at) {
  return turned(mirrored((at - box.xy) / box.zw));
}

vec3 smoothed(vec2 uv, float level) {
  return mix(cubic(uv, floor(level)), cubic(uv, ceil(level)), fract(level));
}

// The coarsest level that still has a few pixels.
float highestLevel(vec2 texels) {
  return floor(log2(max(texels.x, texels.y))) - 2.0;
}

// The picture goes on beyond its edges as its own mirror image. Next to the edge that is as
// sharp as the picture, so that no seam shows. Further out it stretches and blurs, before
// it can be recognized as a mirror image: things in the middle must not show up twice.
vec3 extended(vec2 at) {
  vec2 texels = vec2(textureSize(picture, 0));
  float scale = max(texels.x, texels.y) / max(box.z, box.w);
  float extent = min(max(box.z, box.w), max(size.x, size.y));
  float distance = outside(at);
  vec2 away = at - clamp(at, seen.xy, seen.zw);
  vec2 share = away * away / max(distance * distance, 0.001);
  float busy = dot(share, mix(detail.xy, detail.zw, step(0.0, away)));
  // Fine detail goes right away and larger shapes only slowly. All at once would look like
  // the picture ends there, and later would show that this is a mirror image.
  float eased = distance * 0.17 + distance * distance / extent * 0.3;
  // More blur than this in every direction would mix in what is further inside.
  float blur = min(eased, extent * mix(0.006, 0.03, busy) + distance * 0.05 * busy);
  float level = clamp(log2(max(blur * scale, 1.0)), 0.0, highestLevel(texels));
  vec3 found = smoothed(position(at), level);
  // Along the edge there is more, so that whatever the edge cuts off fans out and dissolves.
  float spread = min(distance * 0.1 + distance * distance / extent * 0.7, extent * 0.16);
  if (spread > 1.0) {
    vec2 along = vec2(-away.y, away.x) / max(distance, 0.001) * spread;
    float total = 1.0;
    for (int tap = 1; tap <= 8; tap++) {
      float offset = float(tap) * 0.3;
      float weight = exp(-0.5 * offset * offset);
      found += weight * (textureLod(picture, position(at + along * offset), level).rgb + textureLod(picture, position(at - along * offset), level).rgb);
      total += 2.0 * weight;
    }
    found /= total;
  }
  return found;
}

// A blurred copy of the picture that is stretched over everything around it.
vec3 copied(vec2 at) {
  vec2 texels = vec2(textureSize(picture, 0));
  float level = min(log2(max(copyBlur * max(texels.x, texels.y), 1.0)), highestLevel(texels));
  vec2 uv = (at - behind.xy) / behind.zw;
  // Beyond the edges of the picture the copy is stretched more, and behind it less. Otherwise
  // whatever is in the middle of the picture would show up again next to it.
  vec2 before = (box.xy - behind.xy) / behind.zw;
  vec2 after = before + box.zw / behind.zw;
  vec2 low = before * copyShown;
  vec2 high = 1.0 - (1.0 - after) * copyShown;
  vec2 between = mix(low, high, (uv - before) / (after - before));
  uv = mix(mix(between, uv * copyShown, lessThan(uv, before)), 1.0 - (1.0 - uv) * copyShown, greaterThan(uv, after));
  return smoothed(turned(uv), level);
}

void main() {
  vec2 at = vec2(gl_FragCoord.x, pixels.y - gl_FragCoord.y) * size / pixels;
  // Transparent pictures lie on a plain background. The rim avoids a line along the edges.
  vec2 rim = min(at - seen.xy, seen.zw - at);
  if (min(rim.x, rim.y) > 3.0) {
    color = vec4(fadeTo, 1.0);
    return;
  }
  vec3 found = copy ? copied(at) : extended(at);
  found = mix(found, fadeTo, fade * smoothstep(0.0, max(size.x, size.y) * 0.34, outside(at)));
  float noise = fract(52.9829189 * fract(dot(gl_FragCoord.xy, vec2(0.06711056, 0.00583715))));
  color = vec4(found + (noise - 0.5) / 255.0, 1.0);
}`;

const uniformNames = ['box', 'behind', 'copy', 'seen', 'detail', 'turns', 'size', 'pixels', 'fadeTo'] as const;

export function intersect(a: Box, b: Box): Box {
  const x = Math.max(a.x, b.x);
  const y = Math.max(a.y, b.y);
  return { x, y, width: Math.max(0, Math.min(a.x + a.width, b.x + b.width) - x), height: Math.max(0, Math.min(a.y + a.height, b.y + b.height) - y) };
}

/**
 * Where the copy of the picture goes that fills everything around it. It is stretched instead
 * of enlarged: a horizon or a wall then goes on at the height that it has in the picture.
 */
export function copyBehind(box: Box, area: { width: number; height: number }): Box {
  const x = Math.min(0, box.x);
  const y = Math.min(0, box.y);
  return { x, y, width: Math.max(area.width, box.x + box.width) - x, height: Math.max(area.height, box.y + box.height) - y };
}

/** How much is going on along an edge, from 0 for a plain color to 1, given its RGBA pixels. */
export function edgeDetail(pixels: Uint8ClampedArray): number {
  const count = pixels.length / 4;
  if (count === 0) return 1;
  let deviation = 0;
  for (let channel = 0; channel < 3; channel++) {
    let sum = 0;
    for (let i = channel; i < pixels.length; i += 4) sum += pixels[i];
    const mean = sum / count;
    for (let i = channel; i < pixels.length; i += 4) deviation += Math.abs(pixels[i] - mean);
  }
  return Math.min(1, Math.max(0, (deviation / count / 3 - 4) / 14));
}

type Sides = [left: number, top: number, right: number, bottom: number];

/** The sides as they are on the screen after quarter turns, clockwise. */
export function turnSides(sides: Sides, turns: number): Sides {
  return sides.map((_, side) => sides[(side - turns + 4) % 4]) as Sides;
}

export function pictureSize(source: ShownPicture['source']): { width: number; height: number } {
  if (source instanceof HTMLImageElement) return { width: source.naturalWidth, height: source.naturalHeight };
  return { width: source.width, height: source.height };
}

/** Undefined where the browser has no WebGL 2. */
export function createPictureExtension(canvas: HTMLCanvasElement, background: string): PictureExtension | undefined {
  const gl = canvas.getContext('webgl2', { alpha: false, antialias: false, depth: false, powerPreference: 'low-power' });
  if (!gl) return undefined;
  const program = gl.createProgram();
  for (const [type, source] of [[gl.VERTEX_SHADER, vertexShader], [gl.FRAGMENT_SHADER, fragmentShader]] as const) {
    const shader = gl.createShader(type);
    if (!shader) return undefined;
    gl.shaderSource(shader, source);
    gl.compileShader(shader);
    gl.attachShader(program, shader);
  }
  gl.linkProgram(program);
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
    console.warn('Unable to extend pictures', gl.getProgramInfoLog(program));
    return undefined;
  }
  gl.useProgram(program);
  const uniforms = Object.fromEntries(uniformNames.map((name) => [name, gl.getUniformLocation(program, name)])) as Record<(typeof uniformNames)[number], WebGLUniformLocation | null>;
  const small = document.createElement('canvas');
  const context = small.getContext('2d', { willReadFrequently: true });
  let texture: WebGLTexture | null = null;
  let loaded: Pick<ShownPicture, 'source' | 'revision'> | undefined;
  let detail: Sides = [1, 1, 1, 1];

  /** Takes over the pixels, unless only the place of the picture has changed. */
  function load(picture: ShownPicture): boolean {
    if (loaded?.source === picture.source && loaded.revision === picture.revision) return true;
    const { width, height } = pictureSize(picture.source);
    if (!gl || !context || width <= 0 || height <= 0) return false;
    // Nothing of it is seen sharp for more than a few pixels.
    const scale = Math.min(1, 1024 / Math.max(width, height));
    small.width = Math.max(1, Math.round(width * scale));
    small.height = Math.max(1, Math.round(height * scale));
    context.fillStyle = background;
    context.fillRect(0, 0, small.width, small.height);
    context.drawImage(picture.source, 0, 0, small.width, small.height);
    const edge = (x: number, y: number, w: number, h: number) => edgeDetail(context.getImageData(x, y, w, h).data);
    detail = [edge(0, 0, 1, small.height), edge(0, 0, small.width, 1), edge(small.width - 1, 0, 1, small.height), edge(0, small.height - 1, small.width, 1)];
    // Always a new texture: after a change of size, the smaller levels of one that is used again
    // can be missing, and the surroundings are black then.
    gl.deleteTexture(texture);
    texture = gl.createTexture();
    gl.bindTexture(gl.TEXTURE_2D, texture);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.MIRRORED_REPEAT);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.MIRRORED_REPEAT);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
    gl.texStorage2D(gl.TEXTURE_2D, Math.floor(Math.log2(Math.max(small.width, small.height))) + 1, gl.RGBA8, small.width, small.height);
    gl.texSubImage2D(gl.TEXTURE_2D, 0, 0, 0, gl.RGBA, gl.UNSIGNED_BYTE, small);
    gl.generateMipmap(gl.TEXTURE_2D);
    loaded = { source: picture.source, revision: picture.revision };
    return true;
  }

  return {
    draw(picture, scene) {
      if (!load(picture)) return false;
      const ratio = Math.min(1, 1920 / scene.canvas.width);
      const width = Math.max(1, Math.round(scene.canvas.width * ratio));
      const height = Math.max(1, Math.round(scene.canvas.height * ratio));
      if (canvas.width !== width || canvas.height !== height) {
        canvas.width = width;
        canvas.height = height;
      }
      // From here on in the coordinates of the canvas.
      const local = ({ x, y, width, height }: Box): Box => ({ x: x - scene.canvas.x, y: y - scene.canvas.y, width, height });
      const box = local(picture.box);
      const seen = intersect(box, local(picture.clip));
      const behind = copyBehind(box, scene.canvas);
      gl.viewport(0, 0, width, height);
      gl.uniform2f(uniforms.size, scene.canvas.width, scene.canvas.height);
      gl.uniform2f(uniforms.pixels, width, height);
      gl.uniform3f(uniforms.fadeTo, ...scene.fadeTo);
      gl.uniform4f(uniforms.box, box.x, box.y, box.width, box.height);
      gl.uniform4f(uniforms.behind, behind.x, behind.y, behind.width, behind.height);
      gl.uniform1i(uniforms.copy, scene.look === 'blur' ? 1 : 0);
      gl.uniform4f(uniforms.seen, seen.x, seen.y, seen.x + seen.width, seen.y + seen.height);
      gl.uniform4f(uniforms.detail, ...turnSides(detail, picture.turns));
      gl.uniform1i(uniforms.turns, picture.turns);
      gl.drawArrays(gl.TRIANGLES, 0, 3);
      return true;
    },
    // Browsers only keep a few contexts, and the garbage collector takes its time.
    dispose: () => gl.getExtension('WEBGL_lose_context')?.loseContext()
  };
}
