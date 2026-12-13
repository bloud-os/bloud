// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { renderMarkdown } from '../markdown';

describe('renderMarkdown', () => {
	it('renders bold, italic, and inline code', () => {
		const html = renderMarkdown('a **b** *c* `d`');
		expect(html).toContain('<strong>b</strong>');
		expect(html).toContain('<em>c</em>');
		expect(html).toContain('<code class="md-code-inline">d</code>');
	});

	it('renders bullet lists', () => {
		const html = renderMarkdown('- one\n- two');
		expect(html).toContain('<ul class="md-list">');
		expect(html).toContain('<li>one</li>');
		expect(html).toContain('<li>two</li>');
	});

	it('renders fenced code blocks escaped', () => {
		const html = renderMarkdown('```\nif (a<b) {}\n```');
		expect(html).toContain('<pre class="md-code-block">');
		expect(html).toContain('a&lt;b');
		expect(html).not.toContain('<b>');
	});

	it('escapes injected HTML so it cannot run', () => {
		const html = renderMarkdown('<script>alert(1)</script> and **bold**');
		expect(html).not.toContain('<script>');
		expect(html).toContain('&lt;script&gt;');
		expect(html).toContain('<strong>bold</strong>');
	});

	it('renders headings', () => {
		const html = renderMarkdown('## Title');
		expect(html).toContain('md-heading');
		expect(html).toContain('Title');
	});
});