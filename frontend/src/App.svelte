<script lang="ts">
  import { App as Backend } from '../bindings/github.com/YahorSviarchkou/berth'

  let engine: string = $state('Connecting to Docker…')
  let failed: boolean = $state(false)

  Backend.Engine()
    .then((e) => {
      engine = `Docker Engine ${e.version}`
    })
    .catch((err: unknown) => {
      failed = true
      engine = err instanceof Error ? err.message : String(err)
    })
</script>

<header>
  <span class="title">Berth</span>
  <span class="engine" class:failed>{engine}</span>
</header>

<style>
  :global(html, body) {
    margin: 0;
    height: 100%;
    background: #141619;
    color: #e6e8eb;
    font-family: system-ui, sans-serif;
    font-size: 14px;
  }

  header {
    display: flex;
    align-items: center;
    gap: 16px;
    height: 48px;
    padding: 0 16px;
    border-bottom: 1px solid #2a2d33;
  }

  .title {
    font-weight: 600;
  }

  .engine {
    color: #9aa0a8;
  }

  .failed {
    color: #f07171;
  }
</style>
