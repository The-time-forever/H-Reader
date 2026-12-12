<template>
  <Teleport to="body">
    <div v-if="open" class="settings-layer" @click.self="close">
      <div class="settings-panel" role="dialog" aria-modal="true" aria-label="设置">
        <div class="settings-header">
          <h3 class="settings-title">设置</h3>
          <button class="settings-close" type="button" :disabled="saving" @click="close" aria-label="关闭设置">×</button>
        </div>

        <nav class="settings-tabs" aria-label="设置分类">
          <button type="button" :aria-pressed="section === 'general'" @click="section = 'general'">通用</button>
          <button type="button" :aria-pressed="section === 'ai'" @click="section = 'ai'">AI 配置</button>
          <button type="button" :aria-pressed="section === 'agents'" @click="section = 'agents'">外部 Agent</button>
        </nav>

        <template v-if="section === 'general'">
          <section class="settings-section">
            <h4>聊天快捷键</h4>
            <label class="settings-label" for="sidebar-send-shortcut">右侧栏发送键</label>
            <select id="sidebar-send-shortcut" v-model="sidebarSendShortcut" class="settings-select">
              <option value="enter">Enter 发送</option>
              <option value="modified-enter">⌘ / Ctrl + Enter 发送</option>
            </select>
          </section>
          <section v-if="update" class="settings-section">
            <h4>软件更新</h4>
            <p v-if="update.currentVersion" class="settings-hint">当前版本 {{ update.currentVersion }}</p>
            <p v-if="update.checkError" class="settings-error" role="alert">{{ update.checkError }}</p>
            <p v-else-if="update.checked && !update.version" class="settings-hint" role="status">当前已是最新版本</p>
            <p v-else-if="update.version" class="settings-hint">发现新版本 {{ update.version }}</p>
            <div class="settings-actions">
              <button class="settings-button secondary" type="button" :disabled="update.checking || update.installing" @click="$emit('check-update')">
                {{ update.checking ? '正在检查…' : '检查更新' }}
              </button>
              <button v-if="update.version" class="settings-button primary" type="button" :disabled="update.checking || update.installing" @click="$emit('show-update')">
                查看更新
              </button>
            </div>
          </section>
        </template>

        <template v-else-if="section === 'ai'">
          <p v-if="loading" class="settings-hint" role="status">正在读取设置…</p>
          <p v-if="error && !editing" class="settings-error" role="alert">{{ error }}</p>

          <template v-if="!loading">
            <section class="settings-section">
              <h4>供应商配置</h4>
              <ul v-if="settings.profiles.length" class="profile-list">
                <li v-for="profile in settings.profiles" :key="profile.id" class="profile-row">
                  <div>
                    <strong>{{ profile.name }}</strong>
                    <small>{{ providers[profile.provider] || profile.provider }} · {{ profile.models.length }} 个模型 · {{ profile.hasKey ? '已设置 Key' : '未设置 Key' }}</small>
                  </div>
                  <button class="settings-button secondary" type="button" :disabled="saving" @click="editProfile(profile)" :aria-label="`编辑 ${profile.name}`">编辑</button>
                </li>
              </ul>
              <button v-if="!editing" class="settings-button secondary" type="button" :disabled="saving" @click="editProfile()">新增供应商</button>

              <form v-if="editing" class="profile-editor" @submit.prevent="submitProfile">
                <label class="settings-label" for="profile-name">配置名称</label>
                <input id="profile-name" v-model.trim="draft.name" class="settings-input" :disabled="saving" required />

                <label class="settings-label" for="profile-provider">供应商</label>
                <select id="profile-provider" v-model="draft.provider" class="settings-select" :disabled="saving || draft.loadingKey" @change="changeProvider">
                  <option v-if="!providers[draft.provider]" :value="draft.provider">{{ draft.provider }}</option>
                  <option v-for="(label, provider) in providers" :key="provider" :value="provider" :disabled="providerUnavailable(provider)">{{ label }}</option>
                </select>

                <template v-if="draft.provider === 'custom'">
                  <label class="settings-label" for="profile-base-url">API 地址</label>
                  <input id="profile-base-url" v-model.trim="draft.baseUrl" class="settings-input" type="url" placeholder="https://example.com/v1" :disabled="saving || draft.loadingKey" required @input="clearSavedKeyOnAddressChange" />
                  <p class="settings-hint">支持 OpenAI 兼容的 Chat Completions 接口。</p>
                </template>

                <label class="settings-label" for="profile-api-key">API Key</label>
                <input
                  id="profile-api-key"
                  v-model.trim="draft.apiKey"
                  class="settings-input"
                  :type="draft.id ? 'text' : 'password'"
                  autocomplete="off"
                  spellcheck="false"
                  autocapitalize="off"
                  :placeholder="canKeepKey ? '留空保留已保存的 Key' : '输入 API Key'"
                  :required="!canKeepKey"
                  :disabled="saving || draft.loadingKey"
                />
                <p v-if="draft.loadingKey" class="settings-hint" role="status">正在读取 API Key…</p>
                <p v-if="draft.keyError" class="settings-error" role="alert">{{ draft.keyError }}</p>
                <label class="settings-label" for="new-model-name">模型列表</label>
                <ul v-if="draft.models.length" class="profile-list">
                  <li v-for="model in draft.models" :key="model" class="profile-row">
                    <small>{{ model }}</small>
                    <button type="button" class="settings-button secondary" :disabled="saving" :aria-label="`删除模型 ${model}`" @click="removeModel(model)">删除</button>
                  </li>
                </ul>
                <div class="model-input-row">
                  <input id="new-model-name" v-model.trim="modelName" class="settings-input" placeholder="输入模型名称" spellcheck="false" :disabled="saving" @keydown.enter.prevent="addModel" />
                  <button type="button" class="settings-button secondary" :disabled="saving || !canAddModel" @click="addModel">添加</button>
                </div>
                <button type="button" class="settings-button secondary" :disabled="!canFetchModels" @click="fetchModels">
                  {{ modelDiscovery.loading ? '正在获取模型列表…' : '获取模型列表' }}
                </button>
                <p v-if="modelDiscovery.error" class="settings-error" role="alert">{{ modelDiscovery.error }}</p>
                <p v-else-if="modelDiscovery.models && !availableFetchedModels.length" class="settings-hint" role="status">
                  {{ modelDiscovery.models.length ? '返回的模型均已添加。' : '供应商未返回模型，可以手动添加。' }}
                </p>
                <fieldset v-if="availableFetchedModels.length" class="fetched-models" aria-labelledby="fetched-model-label" :disabled="saving">
                  <div class="fetched-model-header">
                    <span id="fetched-model-label" class="settings-label">选择要添加的模型</span>
                    <button type="button" class="settings-button secondary" @click="toggleFetchedModels">
                      {{ allFetchedModelsSelected ? '取消全选' : '全选' }}
                    </button>
                  </div>
                  <div class="fetched-model-options">
                    <label v-for="model in availableFetchedModels" :key="model" class="fetched-model-option">
                      <input v-model="modelDiscovery.selected" type="checkbox" :value="model" />
                      <span>{{ model }}</span>
                    </label>
                  </div>
                  <div class="fetched-model-footer">
                    <button type="button" class="settings-button secondary" :disabled="!selectedFetchedModels.length" @click="addFetchedModels">添加所选模型</button>
                  </div>
                </fieldset>
                <select v-if="availablePresets.length" class="settings-select preset-select" aria-label="添加预置模型" :disabled="saving" @change="addPreset">
                  <option value="">添加预置模型</option>
                  <option v-for="model in availablePresets" :key="model.value" :value="model.value">{{ model.label }}</option>
                </select>
                <p v-if="clearedRoutes.length" class="settings-error" role="status">保存后，{{ clearedRoutes.join('、') }}需要重新选择模型。</p>
                <p v-if="error" class="settings-error" role="alert">{{ error }}</p>
                <div class="settings-actions">
                  <button class="settings-button secondary" type="button" :disabled="saving" @click="dismissEditor">取消编辑</button>
                  <button class="settings-button primary" type="submit" :disabled="saving || draft.loadingKey">保存配置</button>
                </div>
              </form>
            </section>

            <section class="settings-section">
              <h4>对话使用的配置</h4>
              <div class="settings-routes">
                <div v-for="route in routes" :key="route.id" class="routing-entry">
                  <label class="settings-label" :for="`${route.id}-api-profile`">{{ route.label }}供应商</label>
                  <select :id="`${route.id}-api-profile`" v-model="choices[route.id].profileId" class="settings-select" :disabled="saving || editing" @change="choices[route.id].model = ''">
                    <option value="">未选择供应商</option>
                    <option v-for="profile in selectableProfiles" :key="profile.id" :value="profile.id">{{ profile.name }}</option>
                  </select>
                  <label class="settings-label" :for="`${route.id}-api-model`">{{ route.label }}模型</label>
                  <select :id="`${route.id}-api-model`" v-model="choices[route.id].model" class="settings-select" :disabled="saving || editing || !choices[route.id].profileId">
                    <option value="">未选择模型</option>
                    <option v-for="model in modelsForRoute(route.id)" :key="model" :value="model">{{ modelLabel(route.id, model) }}</option>
                  </select>
                  <p v-if="route.id === 'sidebar'" class="settings-hint">使用截图提问时，请选择支持图片输入的模型。</p>
                </div>
              </div>
              <div v-if="!editing" class="settings-actions">
                <button class="settings-button secondary" type="button" :disabled="saving" @click="close">关闭</button>
                <button class="settings-button primary" type="button" :disabled="saving || !selectionChanged" @click="submitSelections">保存选择</button>
              </div>
            </section>
          </template>
        </template>

        <template v-else>
          <p v-if="loading" class="settings-hint" role="status">正在读取设置…</p>
          <p v-if="error && !agentDraft" class="settings-error" role="alert">{{ error }}</p>
          <section class="settings-section">
            <h4>外部 Agent（ACP v1）</h4>
            <p class="settings-hint">H-Reader 只以你填写的可执行文件和参数启动程序，不经过 shell，也不会安装外部适配器。Agent 使用它自己的登录、模型和模式设置。</p>
            <ul v-if="acpSettings.agents.length" class="profile-list">
              <li v-for="agent in acpSettings.agents" :key="agent.id" class="profile-row">
                <div>
                  <strong>{{ agent.name }}</strong>
                  <small>{{ agent.executable }}{{ agent.args.length ? ` · ${agent.args.length} 个参数` : '' }}</small>
                </div>
                <div class="settings-inline-actions">
                  <button class="settings-button secondary" type="button" :disabled="saving" @click="editAgent(agent)">编辑</button>
                  <button class="settings-button secondary danger" type="button" :disabled="saving" @click="deleteAgent(agent)">删除</button>
                </div>
              </li>
            </ul>
            <button v-if="!agentDraft" class="settings-button secondary" type="button" :disabled="saving" @click="editAgent()">新增 Agent</button>

            <form v-if="agentDraft" class="profile-editor" @submit.prevent="submitAgent">
              <label class="settings-label" for="acp-agent-name">Agent 名称</label>
              <input id="acp-agent-name" v-model.trim="agentDraft.name" class="settings-input" :disabled="saving" required />

              <label class="settings-label" for="acp-agent-executable">可执行文件</label>
              <input id="acp-agent-executable" v-model.trim="agentDraft.executable" class="settings-input" spellcheck="false"
                placeholder="例如 codex-acp.exe 或完整路径" :disabled="saving" required />
              <p class="settings-hint">名称会通过 PATH 查找，也可以填写绝对路径。不会启动命令行 shell。</p>

              <label class="settings-label">启动参数</label>
              <div v-for="(_, index) in agentDraft.args" :key="index" class="arg-row">
                <input v-model="agentDraft.args[index]" class="settings-input" spellcheck="false" :disabled="saving" :aria-label="`参数 ${index + 1}`" />
                <button type="button" class="settings-button secondary" :disabled="saving" @click="removeArg(index)">删除</button>
              </div>
              <button type="button" class="settings-button secondary" :disabled="saving" @click="addArg">添加参数</button>
              <button type="button" class="settings-button secondary" :disabled="saving" @click="useCodexPreset">检测并填入 Windows Codex ACP</button>
              <p v-if="presetMessage" :class="presetFailed ? 'settings-error' : 'settings-hint'" role="status">{{ presetMessage }}</p>
              <p class="settings-hint">检测原生 <code>codex-acp.exe</code>，或 npm 全局安装的 <code>@agentclientprotocol/codex-acp@2.14.0</code>，使用 <code>node.exe</code> 加上该包的 <code>dist/index.js</code> 启动。需要你自行安装并已用 Codex 登录；H-Reader 不会自动安装或登录。</p>

              <div class="settings-actions">
                <button type="button" class="settings-button secondary" :disabled="saving || agentTest.loading" @click="testAgent">
                  {{ agentTest.loading ? '正在连接…' : '测试连接' }}
                </button>
                <button type="button" class="settings-button secondary" :disabled="saving" @click="dismissAgentEditor">取消编辑</button>
                <button type="submit" class="settings-button primary" :disabled="saving">保存 Agent</button>
              </div>
              <p v-if="agentTest.error" class="settings-error" role="alert">{{ agentTest.error }}</p>
              <p v-else-if="agentTest.result" class="settings-hint" role="status">
                连接成功：{{ agentTest.result.agentName || '外部 Agent' }} · 协议 v{{ agentTest.result.protocolVersion }}
                · {{ agentTest.result.supportsImages ? '支持图片' : '不支持图片' }}
                · {{ agentTest.result.supportsResume ? '支持恢复' : agentTest.result.supportsLoad ? '支持载入' : '不支持恢复' }}
              </p>
            </form>
          </section>

          <section class="settings-section">
            <h4>新会话默认 Agent</h4>
            <label class="settings-label" for="acp-default-agent">右侧栏新会话</label>
            <select id="acp-default-agent" v-model="defaultAgentChoice" class="settings-select" :disabled="saving">
              <option value="">H-Reader 内置</option>
              <option v-for="agent in acpSettings.agents" :key="agent.id" :value="agent.id">{{ agent.name }}</option>
            </select>
            <p class="settings-hint">默认值只用于新建的右侧栏会话。原地问始终使用 H-Reader 内置 Agent。</p>
            <div class="settings-actions">
              <button class="settings-button primary" type="button" :disabled="saving || !defaultAgentChanged" @click="saveDefaultAgent">保存默认 Agent</button>
            </div>
          </section>
        </template>
      </div>
    </div>
  </Teleport>
</template>

<script setup>
import { computed, reactive, ref, watch } from 'vue';
import { sidebarSendShortcut } from '../composables/useChatShortcut';
import { ChatService } from '../../bindings/hreader/services/chat';
import { confirmDelete } from '../composables/useToast';

const props = defineProps({
  open: Boolean,
  settings: { type: Object, required: true },
  acpSettings: { type: Object, default: () => ({ agents: [], defaultAgent: '' }) },
  loading: Boolean,
  saving: Boolean,
  error: String,
  saveProfile: { type: Function, required: true },
  saveAcpAgent: { type: Function, required: true },
  deleteAcpAgent: { type: Function, required: true },
  setDefaultAcpAgent: { type: Function, required: true },
  update: Object,
});

const emit = defineEmits(['update:open', 'save-selections', 'check-update', 'show-update']);

const providers = {
  aliyun: '阿里云百炼',
  deepseek: 'DeepSeek',
  glm: '智谱 GLM',
  openai: 'OpenAI',
  moonshot: 'Moonshot',
  custom: '自定义供应商',
};

const modelOptions = {
  aliyun: [
    { value: 'qwen3.8-flash', label: 'Qwen 3.8 Flash', multimodal: true },
    { value: 'qwen4-max', label: 'Qwen 4 Max', multimodal: true },
    { value: 'qwen3.8-max-0902', label: 'Qwen 3.8 Max (0902)' },
    { value: 'qwen3.7-plus', label: 'Qwen 3.7 Plus', multimodal: true },
    { value: 'kimi-k3.1-pro', label: 'Kimi K3.1 Pro' },
    { value: 'deepseek-v4.1-flash-1017', label: 'DeepSeek V4.1 Flash (1017)' },
    { value: 'deepseek-v4.1-flash', label: 'DeepSeek V4.1 Flash' },
    { value: 'glm-5.3', label: 'GLM-5.3' },
  ],
  deepseek: [
    { value: 'deepseek-flash', label: 'DeepSeek V4.1 Flash', multimodal: true },
    { value: 'deepseek-v4-pro', label: 'DeepSeek V4 Pro' },
  ],
  glm: [
    { value: 'glm-5.3-flash', label: 'GLM-5.3 Flash', multimodal: true },
    { value: 'glm-5.3-flashx', label: 'GLM-5.3 FlashX', multimodal: true },
    { value: 'glm-5.3', label: 'GLM-5.3' },
    { value: 'glm-5.2', label: 'GLM-5.2' },
  ],
};

const routes = [
  { id: 'sidebar', label: '右侧栏对话' },
  { id: 'inline', label: '原地问' },
];
const section = ref('general');
const draft = ref(null);
const modelDiscovery = ref({});
const modelName = ref('');
const choices = reactive({});
const agentDraft = ref(null);
const agentTest = ref({ loading: false, error: '', result: null });
const presetMessage = ref('');
const presetFailed = ref(false);
const defaultAgentChoice = ref('');
const defaultAgentChanged = computed(() => defaultAgentChoice.value !== (props.acpSettings.defaultAgent || ''));
const editing = computed(() => draft.value !== null);
const selectableProfiles = computed(() => props.settings.profiles.filter(profile => profile.hasKey));
const canAddModel = computed(() => modelName.value !== '' && !draft.value?.models.includes(modelName.value));
const availablePresets = computed(() => (modelOptions[draft.value?.provider] || [])
  .filter(model => !draft.value.models.includes(model.value)));
const selectionChanged = computed(() => routes.some(({ id }) =>
  !sameSelection(choices[id], props.settings.selections[id])
));
const clearedRoutes = computed(() => routes.filter(({ id }) => {
  const current = props.settings.selections[id];
  return draft.value?.id && current.profileId === draft.value.id &&
    current.model && !draft.value.models.includes(current.model);
}).map(route => route.label));
const canKeepKey = computed(() => props.settings.profiles.some(profile =>
  profile.id === draft.value?.id && profile.provider === draft.value.provider &&
  profile.baseUrl === draft.value.baseUrl && profile.hasKey
));
const canFetchModels = computed(() => draft.value && props.open && !props.saving &&
  !draft.value.loadingKey && !modelDiscovery.value.loading &&
  (draft.value.apiKey || canKeepKey.value) &&
  (draft.value.provider !== 'custom' || draft.value.baseUrl));
const availableFetchedModels = computed(() => (modelDiscovery.value.models || [])
  .filter(model => !draft.value?.models.includes(model)));
const selectedFetchedModels = computed(() => {
  const selected = new Set(modelDiscovery.value.selected);
  return availableFetchedModels.value.filter(model => selected.has(model));
});
const allFetchedModelsSelected = computed(() =>
  availableFetchedModels.value.length > 0 &&
  selectedFetchedModels.value.length === availableFetchedModels.value.length
);

watch([draft, () => draft.value?.provider, () => draft.value?.baseUrl, () => draft.value?.apiKey], () => {
  modelDiscovery.value = {};
}, { flush: 'sync' });

async function fetchModels() {
  if (!canFetchModels.value) return;
  const discovery = reactive({ loading: true, models: null, selected: [], error: '' });
  modelDiscovery.value = discovery;
  const { provider, baseUrl, apiKey, savedKey } = draft.value;
  try {
    discovery.models = await ChatService.ListAPIModels({ provider, baseUrl, apiKey: apiKey || savedKey });
  } catch (error) {
    discovery.error = error?.message || '获取模型列表失败，请重试或手动添加模型。';
  } finally {
    discovery.loading = false;
  }
}

function toggleFetchedModels() {
  modelDiscovery.value.selected = allFetchedModelsSelected.value ? [] : [...availableFetchedModels.value];
}

function addFetchedModels() {
  draft.value.models.push(...selectedFetchedModels.value);
  modelDiscovery.value.selected = [];
}

function sameSelection(a, b) {
  return a.profileId === b.profileId && a.model === b.model;
}

watch(() => props.open, (open) => {
  if (open) {
    section.value = 'general';
    defaultAgentChoice.value = props.acpSettings.defaultAgent || '';
  } else {
    dismissEditor();
    dismissAgentEditor();
  }
  for (const { id } of routes) choices[id] = { ...props.settings.selections[id] };
}, { immediate: true });

watch(() => props.acpSettings.defaultAgent, (value) => {
  if (!defaultAgentChanged.value) defaultAgentChoice.value = value || '';
});

watch(() => props.settings.selections, (next, previous) => {
  for (const { id } of routes) {
    if (!sameSelection(next[id], previous[id])) choices[id] = { ...next[id] };
  }
});

function profileForRoute(id) {
  return selectableProfiles.value.find(profile => profile.id === choices[id].profileId);
}

function modelsForRoute(id) {
  return profileForRoute(id)?.models || [];
}

function modelLabel(id, name) {
  const options = modelOptions[profileForRoute(id)?.provider] || [];
  const preset = options.find(model => model.value === name);
  return preset?.multimodal ? `${name} · 支持图片` : name;
}

function providerUnavailable(provider) {
  return provider !== 'custom' &&
    props.settings.profiles.some(profile => profile.provider === provider && profile.id !== draft.value?.id);
}

function changeProvider() {
  draft.value.baseUrl = '';
  draft.value.apiKey = '';
  draft.value.models = (modelOptions[draft.value.provider] || []).map(model => model.value);
  modelName.value = '';
}

function clearSavedKeyOnAddressChange(event) {
  const original = props.settings.profiles.find(profile => profile.id === draft.value.id);
  if (original && event.target.value.trim() !== original.baseUrl &&
    draft.value.apiKey === draft.value.savedKey) {
    draft.value.apiKey = '';
  }
}

async function editProfile(profile) {
  modelName.value = '';
  if (profile) {
    const editor = reactive({
      ...profile, models: [...profile.models], apiKey: '', savedKey: '',
      loadingKey: profile.hasKey, keyError: '',
    });
    draft.value = editor;
    if (!profile.hasKey) return;
    try {
      editor.savedKey = await ChatService.GetAPIProfileKey(profile.id);
      if (draft.value === editor) editor.apiKey = editor.savedKey;
    } catch {
      if (draft.value === editor) editor.keyError = '读取已保存的 API Key 失败，请重新打开编辑。';
    } finally {
      editor.loadingKey = false;
    }
    return;
  }
  const provider = Object.keys(providers).find(value => !providerUnavailable(value));
  draft.value = { id: '', name: '', provider, apiKey: '', baseUrl: '', models: [] };
  changeProvider();
}

function addModel() {
  if (!canAddModel.value || props.saving) return;
  draft.value.models.push(modelName.value);
  modelName.value = '';
}

function addPreset(event) {
  if (event.target.value) draft.value.models.push(event.target.value);
  event.target.value = '';
}

function removeModel(model) {
  draft.value.models = draft.value.models.filter(name => name !== model);
}

function dismissEditor() {
  draft.value = null;
  modelName.value = '';
}

function editAgent(agent) {
  agentTest.value = { loading: false, error: '', result: null };
  presetMessage.value = '';
  presetFailed.value = false;
  if (agent) {
    agentDraft.value = { id: agent.id, name: agent.name, executable: agent.executable, args: [...(agent.args || [])] };
    return;
  }
  agentDraft.value = { id: '', name: '', executable: '', args: [] };
}

function dismissAgentEditor() {
  agentDraft.value = null;
  agentTest.value = { loading: false, error: '', result: null };
  presetMessage.value = '';
  presetFailed.value = false;
}

function addArg() {
  if (!agentDraft.value || props.saving) return;
  agentDraft.value.args.push('');
}

function removeArg(index) {
  agentDraft.value?.args.splice(index, 1);
}

async function useCodexPreset() {
  if (!agentDraft.value || props.saving) return;
  presetMessage.value = '';
  presetFailed.value = false;
  try {
    const detected = await ChatService.DetectCodexACPAgent();
    presetMessage.value = detected.message || '';
    presetFailed.value = !detected.found;
    if (!detected.found) return;
    agentDraft.value.name = detected.name || 'Codex ACP';
    agentDraft.value.executable = detected.executable;
    agentDraft.value.args = [...(detected.args || [])];
    agentTest.value = { loading: false, error: '', result: null };
  } catch (error) {
    presetFailed.value = true;
    presetMessage.value = error?.message || String(error);
  }
}

async function testAgent() {
  if (!agentDraft.value || agentTest.value.loading) return;
  agentTest.value = { loading: true, error: '', result: null };
  try {
    agentTest.value.result = await ChatService.TestACPAgent({
      id: agentDraft.value.id, name: agentDraft.value.name,
      executable: agentDraft.value.executable, args: [...agentDraft.value.args],
    });
  } catch (error) {
    agentTest.value.error = error?.message || String(error);
  } finally {
    agentTest.value.loading = false;
  }
}

async function submitAgent() {
  if (props.saving || !agentDraft.value) return;
  const { id, name, executable, args } = agentDraft.value;
  if (await props.saveAcpAgent({ id, name, executable, args: [...args] })) dismissAgentEditor();
}

async function deleteAgent(agent) {
  if (props.saving) return;
  if (!await confirmDelete(agent.name, false)) return;
  if (await props.deleteAcpAgent(agent.id)) {
    if (agentDraft.value?.id === agent.id) dismissAgentEditor();
    if (defaultAgentChoice.value === agent.id) defaultAgentChoice.value = '';
  }
}

async function saveDefaultAgent() {
  await props.setDefaultAcpAgent(defaultAgentChoice.value);
}

function close() {
  if (!props.saving) {
    dismissEditor();
    emit('update:open', false);
  }
}

async function submitProfile() {
  if (props.saving || draft.value.loadingKey) return;
  addModel();
  const { id, name, provider, baseUrl, models, apiKey } = draft.value;
  if (await props.saveProfile({ id, name, provider, baseUrl, models, apiKey })) dismissEditor();
}

function submitSelections() {
  emit('save-selections', { sidebar: { ...choices.sidebar }, inline: { ...choices.inline } });
}
</script>

<style scoped>
.fetched-models {
  min-width: 0;
  margin: 10px 0 0;
  padding: 0;
  border: 1px solid var(--border-color);
  border-radius: 10px;
  background: #fff;
}

.fetched-model-header, .fetched-model-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 10px;
}

.fetched-model-header .settings-label {
  margin: 0;
}

.fetched-model-footer {
  justify-content: flex-end;
}

.fetched-model-options {
  max-height: 200px;
  overflow: auto;
  border-block: 1px solid var(--border-color);
}

.fetched-model-option {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 9px 12px;
  color: var(--text-primary);
  font-size: 13px;
  overflow-wrap: anywhere;
  cursor: pointer;
}

.fetched-model-option + .fetched-model-option {
  border-top: 1px solid var(--border-color);
}

.fetched-model-option:hover {
  background: #f0f2f5;
}

.fetched-model-option:has(input:checked) {
  background: color-mix(in srgb, var(--accent-color) 9%, white);
}

.fetched-model-option input {
  flex: none;
  margin: 0;
  accent-color: var(--accent-color);
}

.settings-layer {
  position: fixed;
  inset: 0;
  z-index: 1000;
  background: rgba(13, 18, 28, 0.22);
  backdrop-filter: blur(2px);
}

.settings-panel {
  position: fixed;
  top: 72px;
  right: 20px;
  width: min(620px, calc(100vw - 40px));
  box-sizing: border-box;
  max-height: calc(100dvh - 88px);
  overflow: auto;
  border-radius: 16px;
  border: 1px solid rgba(0, 0, 0, 0.08);
  background: rgba(255, 255, 255, 0.96);
  box-shadow: 0 16px 48px rgba(0, 0, 0, 0.18);
  padding: 18px;
  color: var(--text-primary);
}

.settings-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}

.settings-title {
  margin: 0;
  font-size: 16px;
  line-height: 1.2;
}

.settings-close {
  width: 30px;
  height: 30px;
  border: none;
  border-radius: 8px;
  background: transparent;
  color: var(--text-secondary);
  cursor: pointer;
  font-size: 22px;
  line-height: 1;
}

.settings-close:hover {
  background: rgba(0, 0, 0, 0.05);
  color: var(--text-primary);
}

.settings-section, .profile-editor {
  margin: 16px 0 0;
  padding: 14px 0 0;
  border: 0;
  border-top: 1px solid var(--border-color);
}

.settings-section h4 {
  margin: 0 0 12px;
  font-size: 14px;
}

.model-input-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.preset-select {
  margin-top: 8px;
}

.settings-tabs {
  display: flex;
  gap: 8px;
  margin-top: 12px;
}

.settings-tabs button {
  border: 0;
  border-radius: 8px;
  background: transparent;
  padding: 7px 13px;
  color: var(--text-secondary);
  cursor: pointer;
  font: inherit;
}

.settings-tabs button:hover {
  background: rgba(0, 0, 0, 0.05);
}

.settings-tabs button[aria-pressed="true"] {
  background: #e7f2fa;
  color: #075a92;
}

.settings-routes {
  display: grid;
  gap: 16px;
}

@media (min-width: 570px) {
  .settings-routes {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.profile-list {
  display: grid;
  gap: 8px;
  padding: 0;
  margin: 0 0 10px;
  list-style: none;
}

.profile-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  border: 1px solid var(--border-color);
  border-radius: 10px;
  padding: 8px 10px;
}

.profile-row strong, .profile-row small {
  display: block;
  overflow-wrap: anywhere;
}

.settings-inline-actions {
  display: flex;
  gap: 6px;
  flex: none;
}

.settings-button.danger {
  color: #a22626;
}

.arg-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 8px;
}

.arg-row .settings-button {
  flex: none;
}

.settings-hint code {
  padding: 1px 4px;
  border-radius: 4px;
  background: rgba(0, 0, 0, 0.06);
  font-size: 11px;
}

.profile-row strong {
  font-size: 13px;
}

.profile-row small {
  margin-top: 2px;
  color: var(--text-secondary);
  font-size: 12px;
}

.settings-error {
  color: #a22626;
  font-size: 13px;
  overflow-wrap: anywhere;
}

.settings-label:not(:first-child) {
  margin-top: 12px;
}

.settings-label {
  display: block;
  margin-bottom: 8px;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
}

.settings-input {
  width: 100%;
  box-sizing: border-box;
  border: 1px solid var(--border-color);
  border-radius: 10px;
  background: #fff;
  padding: 11px 12px;
  font-size: 14px;
  color: var(--text-primary);
  outline: none;
}

.settings-input:focus {
  border-color: var(--accent-color);
  box-shadow: 0 0 0 3px rgba(0, 122, 204, 0.12);
}

.settings-select {
  width: 100%;
  box-sizing: border-box;
  border: 1px solid var(--border-color);
  border-radius: 10px;
  background: #fff;
  padding: 11px 12px;
  font-size: 14px;
  color: var(--text-primary);
  outline: none;
  cursor: pointer;
  appearance: none;
  background-image: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='12' height='12' viewBox='0 0 12 12'%3E%3Cpath fill='%23666' d='M6 8L1 3h10z'/%3E%3C/svg%3E");
  background-repeat: no-repeat;
  background-position: right 12px center;
  padding-right: 36px;
}

.settings-select:focus {
  border-color: var(--accent-color);
  box-shadow: 0 0 0 3px rgba(0, 122, 204, 0.12);
}

.settings-hint {
  margin: 10px 0 0;
  font-size: 12px;
  line-height: 1.5;
  color: var(--text-secondary);
}

.settings-actions {
  margin-top: 18px;
  display: flex;
  justify-content: flex-end;
  gap: 10px;
}

.settings-button {
  min-width: 78px;
  height: 34px;
  border: none;
  border-radius: 10px;
  padding: 0 14px;
  font-size: 13px;
  cursor: pointer;
}

.settings-button.secondary {
  background: #f0f2f5;
  color: var(--text-primary);
}

.settings-button.primary {
  background: var(--accent-color);
  color: #fff;
}

.settings-button:disabled {
  opacity: 0.55;
  cursor: default;
}

.settings-button:not(:disabled):hover {
  opacity: 0.95;
}


</style>
