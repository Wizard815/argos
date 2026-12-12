<script lang="ts">
  // Shows a GLB: drag to turn, scroll to zoom. three.js loads only when a
  // mesh is opened, so the rest of the UI stays small.
  import { onDestroy, onMount } from "svelte";

  let { url, label = "3D model" }: { url: string; label?: string } = $props();

  let host: HTMLDivElement;
  let status = $state("Loading the model...");
  let stop: (() => void) | null = null;

  onMount(() => {
    let cancelled = false;
    (async () => {
      try {
        const THREE = await import("three");
        const { GLTFLoader } = await import("three/examples/jsm/loaders/GLTFLoader.js");
        const { OrbitControls } = await import("three/examples/jsm/controls/OrbitControls.js");
        if (cancelled) return;

        const renderer = new THREE.WebGLRenderer({ antialias: true, alpha: true });
        renderer.setPixelRatio(Math.min(window.devicePixelRatio, 2));
        renderer.outputColorSpace = THREE.SRGBColorSpace;
        host.appendChild(renderer.domElement);

        const scene = new THREE.Scene();
        scene.add(new THREE.HemisphereLight(0xffffff, 0x444455, 2.2));
        const sun = new THREE.DirectionalLight(0xffffff, 2.5);
        sun.position.set(3, 5, 4);
        scene.add(sun);
        const camera = new THREE.PerspectiveCamera(40, 1, 0.01, 100);
        const controls = new OrbitControls(camera, renderer.domElement);
        controls.enableDamping = true;
        controls.autoRotate = true;
        controls.autoRotateSpeed = 1.2;
        controls.addEventListener("start", () => (controls.autoRotate = false));

        const resize = () => {
          const w = host.clientWidth || 400;
          const h = host.clientHeight || 400;
          renderer.setSize(w, h, false);
          renderer.domElement.style.width = "100%";
          renderer.domElement.style.height = "100%";
          camera.aspect = w / h;
          camera.updateProjectionMatrix();
        };
        const ro = new ResizeObserver(resize);
        ro.observe(host);
        resize();

        const gltf = await new GLTFLoader().loadAsync(url);
        if (cancelled) return;
        const model = gltf.scene;
        const box = new THREE.Box3().setFromObject(model);
        const size = box.getSize(new THREE.Vector3()).length() || 1;
        const center = box.getCenter(new THREE.Vector3());
        model.position.sub(center);
        scene.add(model);
        camera.position.set(0, size * 0.25, size * 1.4);
        controls.target.set(0, 0, 0);
        controls.update();
        status = "";

        let frame = 0;
        const tick = () => {
          frame = requestAnimationFrame(tick);
          controls.update();
          renderer.render(scene, camera);
        };
        tick();

        stop = () => {
          cancelAnimationFrame(frame);
          ro.disconnect();
          controls.dispose();
          scene.traverse((o) => {
            const m = o as unknown as { geometry?: { dispose(): void }; material?: { dispose(): void } | { dispose(): void }[] };
            m.geometry?.dispose();
            const mats = Array.isArray(m.material) ? m.material : m.material ? [m.material] : [];
            mats.forEach((x) => x.dispose());
          });
          renderer.dispose();
          renderer.domElement.remove();
        };
      } catch (err) {
        status = `Couldn't show the model: ${err instanceof Error ? err.message : String(err)}. Download it and open it in Blender instead.`;
      }
    })();
    return () => {
      cancelled = true;
    };
  });

  onDestroy(() => stop?.());
</script>

<div class="relative h-full w-full min-h-64" role="img" aria-label={label}>
  <div bind:this={host} class="absolute inset-0"></div>
  {#if status}
    <p class="absolute inset-0 flex items-center justify-center p-4 text-center text-sm text-muted-foreground" role="status">{status}</p>
  {/if}
</div>
