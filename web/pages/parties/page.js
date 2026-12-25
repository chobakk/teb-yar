// #/customers, #/customers/new, #/customers/import, #/customers/12 and the same for suppliers.
import { KINDS } from './common.js';
import { renderList } from './list.js';
import { renderDetail } from './detail.js';
import { renderImport } from './import.js';

export const partyPage = kind => ({
  title: KINDS[kind].many,
  render(el, { id, query }) {
    if (id === 'import') return renderImport(el, KINDS[kind]);
    if (id && id !== 'new') return renderDetail(el, KINDS[kind], id, query);
    return renderList(el, KINDS[kind], query, id === 'new');
  },
});
