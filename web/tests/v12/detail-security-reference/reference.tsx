import ReactDOM from 'react-dom/client';
import {App,ConfigProvider} from 'antd';
import zhCN from 'antd/locale/zh_CN';
import {PageVisualReferenceShell,referenceTheme} from '../page-visual-reference/Shell';
import '../page-visual-reference/design.css';
import {DetailVisualReference} from './DetailVisualReference';
const state=new URLSearchParams(location.search).get('state')||'SL-028';
ReactDOM.createRoot(document.getElementById('root')!).render(<ConfigProvider locale={zhCN} theme={{token:referenceTheme}}><App><PageVisualReferenceShell route="/resources/detail"><DetailVisualReference state={state}/></PageVisualReferenceShell></App></ConfigProvider>);
