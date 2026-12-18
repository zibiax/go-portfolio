<script>
    // One repository as a row in the projects table. `liveHost` is set when
    // the repository is deployed on one of the evenbom.se hosts.
    let { project, liveHost = '' } = $props();

    function formatPushed(value) {
        if (!value) return '';
        const date = new Date(value);
        if (Number.isNaN(date.getTime())) return '';

        const days = Math.floor((Date.now() - date.getTime()) / 86400000);
        if (days <= 0) return 'today';
        if (days === 1) return 'yesterday';
        if (days < 30) return `${days}d ago`;
        if (days < 365) return `${Math.round(days / 30)}mo ago`;
        return `${Math.round(days / 365)}y ago`;
    }

    const pushed = $derived(formatPushed(project.lastUpdated));
    const fullDate = $derived(project.lastUpdated ? new Date(project.lastUpdated).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' }) : '');
</script>

<li class="repo">
    <span class="name">
        <a href={project.url} rel="noopener noreferrer">{project.name}</a>
        {#if liveHost}
            <a class="live" href="https://{liveHost}/" title="Running at {liveHost}">live</a>
        {/if}
    </span>
    <span class="about">
        {#if project.description}
            {project.description}
        {:else}
            <span class="none">no description</span>
        {/if}
        {#if project.stars > 0}
            <span class="stars">{project.stars} {project.stars === 1 ? 'star' : 'stars'}</span>
        {/if}
    </span>
    <span class="lang" class:empty={!project.language}>{project.language || '-'}</span>
    <span class="pushed" title={fullDate}>{pushed}</span>
</li>

<style>
    .repo {
        display: grid;
        grid-template-columns: var(--repo-cols);
        column-gap: 2ch;
        padding: 0.55rem 0;
        border-bottom: 1px dashed var(--line);
        align-items: baseline;
    }

    .name {
        display: flex;
        flex-wrap: wrap;
        align-items: baseline;
        gap: 0 1ch;
        min-width: 0;
        overflow-wrap: anywhere;
    }

    .name a:first-child {
        color: var(--fg);
        font-weight: 700;
        text-decoration: none;
    }

    .name a:first-child:hover {
        color: var(--amber);
        text-decoration: underline;
    }

    .live {
        font-size: 0.75rem;
        font-weight: 700;
        line-height: 1.4;
        color: var(--on-chip);
        background: var(--green);
        border-radius: 3px;
        padding: 0 0.75ch;
        text-decoration: none;
    }

    .live:hover {
        color: var(--on-chip);
        background: var(--amber);
    }

    .about {
        color: var(--dim);
    }

    .none {
        opacity: 0.7;
    }

    .stars {
        white-space: nowrap;
        color: var(--amber);
        margin-left: 1ch;
    }

    .lang {
        color: var(--fg);
    }

    .pushed {
        text-align: right;
        color: var(--dim);
        font-variant-numeric: tabular-nums;
        white-space: nowrap;
    }

    @media (max-width: 760px) {
        .repo {
            grid-template-columns: minmax(0, 1fr) auto;
            row-gap: 0.2rem;
            padding: 0.75rem 0;
        }

        .about {
            grid-column: 1 / -1;
            grid-row: 2;
        }

        .lang {
            grid-column: 1;
            grid-row: 3;
            color: var(--dim);
        }

        .lang.empty {
            display: none;
        }

        .pushed {
            grid-column: 2;
            grid-row: 1;
        }
    }
</style>
