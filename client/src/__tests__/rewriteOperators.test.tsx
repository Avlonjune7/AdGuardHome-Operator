import React from 'react';
import ReactDOM from 'react-dom';
import { act } from 'react-dom/test-utils';
import { afterEach, describe, expect, it, vi } from 'vitest';
import Form from '../components/Filters/Rewrites/Form';
import i18n from '../i18n';
import apiClient from '../api/Api';
import { operatorLabel } from '../helpers/rewriteOperators';

let container: HTMLDivElement;
afterEach(() => {
    if (container) {
        ReactDOM.unmountComponentAtNode(container);
        container.remove();
    }
    vi.restoreAllMocks();
});

describe('operator rewrites', () => {
    it.each([
        ['cmcc', 'unicom'],
        ['cmcc', 'overseas'],
        ['overseas', ''],
    ])('edits %s to %s while preserving a disabled rule', async (previousOperator, nextOperator) => {
        container = document.createElement('div');
        document.body.appendChild(container);
        const submit = vi.fn();
        act(() => {
            ReactDOM.render(<Form processingAdd={false} toggleRewritesModal={() => {}}
                currentRewrite={{ domain: 'example.org', answer: '192.0.2.1', operator: previousOperator, enabled: false }}
                onSubmit={submit} />, container);
        });
        const select = container.querySelector('select')!;
        expect(select.value).toBe(previousOperator);
        expect(Array.from(select.options).map((option) => option.text)).toEqual(['默认', '中国移动', '中国联通', '中国电信', '海外']);
        await act(async () => {
            select.value = nextOperator;
            select.dispatchEvent(new Event('change', { bubbles: true }));
        });
        await act(async () => {
            container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
        });
        expect(submit).toHaveBeenCalledWith({ domain: 'example.org', answer: '192.0.2.1', operator: nextOperator, enabled: false });
    });

    it('uses Chinese labels and only bundles the Chinese locale', () => {
        expect(operatorLabel()).toBe('默认');
        expect(operatorLabel('chinanet')).toBe('中国电信');
        expect(operatorLabel('overseas')).toBe('海外');
        expect(i18n.language).toBe('zh-cn');
        expect(Object.keys(i18n.options.resources!)).toEqual(['zh-cn']);
        expect(i18n.t('dns_rewrites')).toBe('DNS 重写');
    });

    it.each(['cmcc', 'overseas'])('sends the %s identity when deleting a rule', async (operator) => {
        const request = vi.spyOn(apiClient, 'makeRequest').mockResolvedValue({});
        const rule = { domain: 'example.org', answer: '192.0.2.1', operator };
        await apiClient.deleteRewrite(rule);
        expect(request).toHaveBeenCalledWith('rewrite/delete', 'POST', { data: rule });
    });
});
